package page

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/kanrichan/resvg-go"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"golang.org/x/image/font/gofont/goregular"
)

// Use geometry and escaped text only. No user-provided SVG, URLs or styles.
type canvas struct{ strings.Builder }

var palette = []string{"#2563eb", "#059669", "#d97706", "#9333ea", "#0891b2", "#e11d48"}

func (c *canvas) draw(format string, args ...any) { fmt.Fprintf(&c.Builder, format, args...) }

func (c *canvas) text(x, y, size, w int, s, color string) {
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return ' '
		}
		return r
	}, s)
	runes := []rune(s)
	length := 0
	for i, r := range runes {
		length += size
		if r < 128 {
			length -= size * 2 / 5
		}
		if length > w {
			s = string(runes[:i]) + "…"
			break
		}
	}
	c.draw(`<text x="%d" y="%d" font-size="%d" fill="%s">%s</text>`, x, y, size, color, html.EscapeString(s))
}

func (c *canvas) node(n sdk.PageNode, x, y, w int) int {
	const ink = "#172033"
	const muted = "#64748b"
	if n.Type == "Page" || n.Type == "Grid" || n.Type == "Row" || n.Type == "Section" || n.Type == "Card" {
		if n.Title != "" {
			c.text(x, y+26, 22, w, n.Title, ink)
			y += 44
		}
		cols := max(1, n.Columns)
		if n.Type == "Grid" && n.Columns == 0 {
			cols = 12
		}
		if n.Type == "Row" {
			cols = max(1, len(n.Children))
		}
		used, bottom := 0, y
		for _, ch := range n.Children {
			span := min(cols, ch.Span)
			if span == 0 {
				span = cols
				if n.Type == "Row" {
					span = 1
				}
			}
			if span*(w+16)/cols < 140 {
				span = cols
			}
			if used+span > cols {
				y = bottom + 16
				used = 0
			}
			left := x + used*(w+16)/cols
			right := x + (used+span)*(w+16)/cols - 16
			bottom = max(bottom, c.node(ch, left, y, right-left))
			used += span
		}
		return bottom
	}
	if n.Type == "Text" {
		c.text(x, y+22, 16, w, n.Value, ink)
		return y + 34
	}
	h := n.Height
	if h == 0 {
		h = 270
		if n.Type == "Stat" {
			h = 122
		}
	}
	h = max(112, h)
	c.draw(`<rect x="%d" y="%d" width="%d" height="%d" rx="12" fill="white" stroke="#dbe3ed"/>`, x, y, w, h)
	c.text(x+18, y+29, 15, w-42, n.Title, muted)
	if n.Type == "Table" && len(n.Frames) > 0 {
		fs := n.Frames[0].Fields
		cw := (w - 32) / max(1, len(fs))
		for i, f := range fs {
			c.text(x+16+cw*i, y+57, 13, cw-6, f.Name, ink)
			for j, v := range f.Values {
				if 88+j*22 > h {
					break
				}
				text := fmt.Sprint(v)
				if stamp, ok := v.(float64); ok && f.Type == "time" {
					text = time.UnixMilli(int64(stamp)).UTC().Format("15:04:05")
				}
				c.text(x+16+cw*i, y+81+j*22, 13, cw-6, text, muted)
			}
		}
		return y + h
	}
	type line struct {
		name   string
		values []float64
		times  []float64
	}
	lines := []line{}
	low, high := 0., 0.
	earliest, latest := math.Inf(1), math.Inf(-1)
	for _, f := range n.Frames {
		var axis, timestamps []any
		for _, field := range f.Fields {
			if field.Type == "string" || field.Type == "time" {
				if field.Type == "string" {
					axis = field.Values
				} else {
					timestamps = field.Values
				}
				break
			}
		}
		for _, field := range f.Fields {
			if field.Type != "number" || len(field.Values) == 0 {
				continue
			}
			l := line{name: f.Name}
			if field.Name != "value" || l.name == "" {
				l.name = field.Name
			}
			for idx, v := range field.Values {
				val, ok := v.(float64)
				if !ok {
					continue
				}
				if n.Type == "PieChart" && len(n.Frames) == 1 && len(f.Fields) == 2 && idx < len(axis) {
					lines = append(lines, line{name: fmt.Sprint(axis[idx]), values: []float64{val}})
					continue
				}
				if idx < len(timestamps) {
					if t, ok := timestamps[idx].(float64); ok {
						earliest = math.Min(earliest, t)
						latest = math.Max(latest, t)
						l.times = append(l.times, t)
					}
				}
				l.values = append(l.values, val)
				low = math.Min(low, val)
				high = math.Max(high, val)
			}
			if len(l.values) > 0 {
				lines = append(lines, l)
			}
		}
	}
	if n.Type == "Stat" || n.Type == "Gauge" || len(lines) == 0 {
		v := n.Value
		if v == "" && len(lines) > 0 {
			vs := lines[0].values
			v = fmt.Sprintf("%.6g", vs[len(vs)-1])
		}
		if v == "" {
			v = "—"
		}
		c.text(x+18, y+80, 32, w-42, v+n.Unit, ink)
		if n.Type == "Gauge" {
			c.draw(`<rect x="%d" y="%d" width="%d" height="9" rx="4" fill="#dbeafe"/><rect x="%d" y="%d" width="%.1f" height="9" rx="4" fill="#2563eb"/>`, x+18, y+h-28, w-36, x+18, y+h-28, percent(v)*float64(w-36))
		}
		return y + h
	}
	if high == low {
		high++
	}
	if n.Type == "PieChart" {
		sum := 0.
		for _, l := range lines {
			sum += math.Max(0, l.values[len(l.values)-1])
		}
		radius := float64(min(h-84, w-32)) / 2
		circumference := 2 * math.Pi * radius * .75
		offset := 0.
		for i, l := range lines {
			if sum == 0 {
				break
			}
			seg := circumference * math.Max(0, l.values[len(l.values)-1]) / sum
			c.draw(`<circle cx="%d" cy="%d" r="%f" stroke="%s" fill="none" stroke-width="%f" stroke-dasharray="%f %f" stroke-dashoffset="%f"/>`, x+w/2, y+h/2+5, radius*.75, palette[i%len(palette)], radius*.5, seg, circumference, -offset)
			offset += seg
		}
	} else {
		pw, ph := float64(w-85), float64(h-104)
		if fs := n.Frames[0].Fields; len(fs) > 0 {
			for _, f := range fs {
				if (f.Type != "time" && f.Type != "string") || len(f.Values) == 0 {
					continue
				}
				ticks := min(6, len(f.Values), max(1, (w-85)/96))
				for i := 0; i < ticks; i++ {
					pos := i * (len(f.Values) - 1) / max(1, ticks-1)
					label := fmt.Sprint(f.Values[pos])
					if ts, ok := f.Values[pos].(float64); ok && f.Type == "time" {
						if latest > earliest {
							ts = earliest + (latest-earliest)*float64(i)/float64(max(1, ticks-1))
						}
						label = time.UnixMilli(int64(ts)).UTC().Format("01/02 15:04")
					}
					c.text(x+35+i*(w-100)/max(1, ticks-1), y+h-37, 11, 85, label, muted)
				}
				break
			}
		}
		for i := 0; i <= 3; i++ {
			top := y + 48 + int(ph*float64(i)/3)
			c.text(x+12, top+4, 11, 50, fmt.Sprintf("%.3g", high-(high-low)*float64(i)/3), muted)
			c.draw(`<path stroke="#e2e8f0" d="M%d %d h%d"/>`, x+65, top, w-85)
		}
		for i, l := range lines {
			color := palette[i%len(palette)]
			bars := n.Type == "BarChart"
			var path strings.Builder
			for j, v := range l.values {
				cx := float64(x+65) + pw*float64(j)/float64(max(1, len(l.values)-1))
				if len(l.times) == len(l.values) && latest > earliest {
					cx = float64(x+65) + pw*(l.times[j]-earliest)/(latest-earliest)
				} else if len(l.values) == 1 {
					cx += pw / 2
				}
				cy := float64(y+48) + ph*(high-v)/(high-low)
				if bars {
					bw := pw / float64(len(l.values)*len(lines))
					cx = float64(x+65) + float64(j*len(lines)+i)*bw
					base := float64(y+48) + ph*high/(high-low)
					c.draw(`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, cx, math.Min(cy, base), bw*.8, math.Abs(cy-base), color)
				} else if len(l.values) == 1 {
					c.draw(`<circle cx="%f" cy="%f" r="4" fill="%s"/>`, cx, cy, color)
				} else {
					fmt.Fprintf(&path, "%.1f,%.1f ", cx, cy)
				}
			}
			if path.Len() > 0 {
				c.draw(`<polyline fill="none" stroke="%s" stroke-width="2" points="%s"/>`, color, path.String())
			}
		}
	}
	for i, l := range lines {
		if i >= 4 {
			break
		}
		cw := (w - 32) / min(4, len(lines))
		c.text(x+16+i*cw, y+h-14, 12, cw-12, l.name, palette[i%len(palette)])
	}
	return y + h
}

func percent(text string) float64 {
	var x float64
	fmt.Sscan(text, &x)
	if math.IsNaN(x) {
		return 0
	}
	return max(0, min(1, x/100))
}

var rasterLock sync.Mutex

func Export(ctx context.Context, root sdk.PageNode, width int, format string) ([]byte, error) {
	if width == 0 {
		width = 1200
	}
	if width < 320 || width > 2400 {
		return nil, ErrInvalid
	}
	var c canvas
	height := c.node(root, 24, 22, width-48) + 24
	if height > 8192 || height*width > 10000000 || c.Len() > 8<<20 {
		return nil, ErrInvalid
	}
	svg := []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" font-family="Go, Noto Sans CJK SC, sans-serif"><rect width="100%%" height="100%%" fill="#f8fafc"/>%s</svg>`, width, height, c.String()))
	if format == "svg" {
		return svg, nil
	}
	if format != "pdf" && format != "png" {
		return nil, ErrInvalid
	}
	rasterLock.Lock()
	defer rasterLock.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	engine, err := resvg.NewContext(ctx)
	if err != nil {
		return nil, err
	}
	defer engine.Close()
	renderer, err := engine.NewRenderer()
	if err != nil {
		return nil, err
	}
	defer renderer.Close()
	if err = renderer.LoadFontData(goregular.TTF); err != nil {
		return nil, err
	}
	font := os.Getenv("AGENTUSE_PAGE_FONT")
	if font == "" {
		font = "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"
	}
	if data, e := os.ReadFile(font); e == nil {
		if err = renderer.LoadFontData(data); err != nil {
			return nil, err
		}
	}
	png, err := renderer.Render(svg)
	if err != nil || format == "png" {
		return png, err
	}
	doc := fpdf.NewCustom(&fpdf.InitType{UnitStr: "pt", Size: fpdf.SizeType{Wd: float64(width), Ht: float64(height)}})
	doc.AddPage()
	opt := fpdf.ImageOptions{ImageType: "PNG"}
	doc.RegisterImageOptionsReader("report", opt, bytes.NewReader(png))
	doc.ImageOptions("report", 0, 0, float64(width), float64(height), false, opt, 0, "")
	var pdf bytes.Buffer
	err = doc.Output(&pdf)
	return pdf.Bytes(), err
}
