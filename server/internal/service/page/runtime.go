package page

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/fastschema/qjs"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/asset"
)

//go:embed runtime.js
var runtimeJS string

var slots = make(chan struct{}, 4)

type session struct {
	s                            *Service
	ctx                          context.Context
	user                         sdk.User
	from, to                     int64
	queries, nodes, pages, bytes int
	stack                        map[string]bool
	cache                        map[string]string
	runAssets, usedAssets        map[string]int64
}

func (s *Service) Render(ctx context.Context, u sdk.User, r sdk.RenderRequest, runAssets map[string]int64) (sdk.PageRender, error) {
	return s.render(ctx, u, r, runAssets, nil)
}

func (s *Service) render(ctx context.Context, u sdk.User, r sdk.RenderRequest, runAssets, used map[string]int64) (sdk.PageRender, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return sdk.PageRender{}, ErrInvalid
	}
	if (r.Source == "") == (r.Name == "") || len(r.Assets) > 64 || len(r.Params) > 32 {
		return sdk.PageRender{}, ErrInvalid
	}
	if r.To == 0 {
		r.To = s.Now().Unix()
	}
	if r.From == 0 {
		r.From = r.To - 3600
	}
	if r.From < 0 || r.To <= r.From || r.To-r.From > 31*86400 {
		return sdk.PageRender{}, ErrInvalid
	}
	run := session{s: s, ctx: ctx, user: u, from: r.From, to: r.To, stack: map[string]bool{}, cache: map[string]string{}, runAssets: runAssets, usedAssets: used}
	return run.page(r, 1)
}

func (r *session) page(in sdk.RenderRequest, depth int) (sdk.PageRender, error) {
	var out sdk.PageRender
	r.pages++
	if r.pages > 16 || depth > 5 || r.stack[in.Name] {
		return out, fmt.Errorf("%w: 页面嵌套过深或循环引用", ErrInvalid)
	}
	r.stack[in.Name] = true
	defer delete(r.stack, in.Name)
	if in.Name != "" {
		// A run is authorized for its own temporary source, not the user's saved pages.
		if r.runAssets != nil {
			return out, ErrDenied
		}
		src, err := r.s.Source(r.ctx, r.user, in.Name, in.Version, false)
		if err != nil {
			return out, err
		}
		in.Source, in.Assets, out.Version = src.Source, src.Assets, src.Version
	}
	code, err := r.s.compiler.compile(in.Source)
	if err != nil {
		return out, err
	}
	refs := map[string]int64{}
	for _, pin := range in.Assets {
		refs[pin.AssetID] = pin.AssetVersion
	}
	if in.Params == nil {
		in.Params = map[string]string{}
	}
	input, _ := json.Marshal(map[string]any{"params": in.Params, "from": r.from, "to": r.to})
	script := "const input=JSON.parse(" + quote(string(input)) + ");\n" + runtimeJS + "\n;(function(){\n" + code + "\n})();result"
	raw, err := r.evaluate(script, refs)
	if err != nil {
		return out, err
	}
	r.bytes += len(raw)
	if r.bytes > 4<<20 || json.Unmarshal([]byte(raw), &out.Root) != nil {
		return out, ErrInvalid
	}
	err = r.validate(&out.Root, depth, 0)
	return out, err
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

func (r *session) validate(n *sdk.PageNode, depth, level int) error {
	r.nodes++
	if r.nodes > 500 || level > 32 || n.Span < 0 || n.Span > 12 || n.Columns < 0 || n.Columns > 12 || n.Height < 0 || n.Height > 1200 || len(n.Title) > 512 || len(n.Value) > 16384 || len(n.Unit) > 64 {
		return ErrInvalid
	}
	switch n.Type {
	case "Page", "Grid", "Row", "Card", "Section", "Stat", "TimeSeries", "BarChart", "PieChart", "Gauge", "Text", "Table":
	case "PageEmbed":
		if !validName.MatchString(n.Name) {
			return ErrInvalid
		}
		child, err := r.page(sdk.RenderRequest{Name: n.Name, Version: n.Version, Params: n.Params}, depth+1)
		if err != nil {
			return err
		}
		child.Root.Span = n.Span
		*n = child.Root
		return nil
	default:
		return fmt.Errorf("%w: 未知组件 %q", ErrInvalid, n.Type)
	}
	for _, frame := range n.Frames {
		if len(frame.Fields) > 128 {
			return ErrInvalid
		}
		for _, f := range frame.Fields {
			if len(f.Values) != len(frame.Fields[0].Values) {
				return ErrInvalid
			}
			switch f.Type {
			case "time", "number", "string", "boolean":
			default:
				return ErrInvalid
			}
			for _, v := range f.Values {
				switch v.(type) {
				case nil:
				case float64:
					if f.Type != "time" && f.Type != "number" {
						return ErrInvalid
					}
				case string:
					if f.Type != "string" {
						return ErrInvalid
					}
				case bool:
					if f.Type != "boolean" {
						return ErrInvalid
					}
				default:
					return ErrInvalid
				}
			}
		}
	}
	for i := range n.Children {
		if err := r.validate(&n.Children[i], depth, level+1); err != nil {
			return err
		}
	}
	return nil
}

func (r *session) query(ctx context.Context, raw string, pins map[string]int64) (string, error) {
	r.queries++
	if r.queries > 64 || len(raw) > 32768 {
		return "", ErrInvalid
	}
	var arg struct {
		Datasource, Query string
		Params            map[string]string
		Range             bool
	}
	if err := json.Unmarshal([]byte(raw), &arg); err != nil {
		return "", ErrInvalid
	}
	a, err := r.s.Assets.Resolve(ctx, r.user, arg.Datasource)
	if err != nil {
		return "", err
	}
	v := pins[a.ID]
	if a.Code == asset.BuiltinCode {
		v = 1
	}
	if v <= 0 || r.runAssets != nil && r.runAssets[a.ID] != v {
		return "", asset.ErrDenied
	}
	if r.usedAssets != nil {
		r.usedAssets[a.ID] = v
	}
	key := fmt.Sprintf("%s/%d/%s", a.ID, v, raw)
	if cached, ok := r.cache[key]; ok {
		return cached, nil
	}
	q := sdk.DataQuery{Query: arg.Query, Params: arg.Params, To: r.to}
	if arg.Range || a.Kind == "database" {
		q.From = r.from
		q.Step = max(10, (r.to-r.from)/300)
	}
	data, err := r.s.Assets.Query(ctx, r.user, sdk.AssetRef{AssetID: a.ID, AssetVersion: v}, q, false)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(map[string]any{"frames": data})
	if err != nil {
		return "", ErrInvalid
	}
	r.bytes += len(b)
	if r.bytes > 4<<20 {
		return "", ErrInvalid
	}
	r.cache[key] = string(b)
	return string(b), nil
}

func (r *session) evaluate(script string, pins map[string]int64) (output string, err error) {
	// wazero closes a running module when its deadline expires. qjs surfaces
	// calls on closed modules (including cleanup) as panics.
	defer func() {
		if recover() != nil {
			output = ""
			err = fmt.Errorf("%w: JavaScript 超时或超出资源限制", ErrInvalid)
		}
	}()
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	// qjs defaults to mounting the working directory. Supply an absent guest
	// root in a private temporary directory so it cannot access host files.
	dir, err := os.MkdirTemp("", "page-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	vm, err := qjs.New(qjs.Option{Context: ctx, CloseOnContextDone: true, CWD: filepath.Join(dir, "absent"), MemoryLimit: 32 << 20, MaxStackSize: 512 << 10, Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		return "", err
	}
	defer vm.Close()
	// The first VM compiles QuickJS WASM under the overall render deadline.
	// Start the per-page execution budget only once the VM is ready.
	timer := time.AfterFunc(5*time.Second, cancel)
	defer timer.Stop()
	var queryErr error
	vm.Context().SetFunc("__query", func(t *qjs.This) (*qjs.Value, error) {
		if len(t.Args()) != 1 || !t.Args()[0].IsString() {
			return nil, errors.New("invalid query")
		}
		data, e := r.query(ctx, t.Args()[0].String(), pins)
		if e != nil {
			queryErr = e
			data = `{"error":"query failed"}`
		}
		return t.Context().NewString(data), nil
	})
	promise, err := vm.Eval("index.js", qjs.Code(script))
	if err == nil {
		value := promise
		if promise.IsPromise() {
			value, err = promise.Await()
		}
		if err == nil {
			defer value.Free()
			return value.String(), nil
		}
	}
	if queryErr != nil {
		return "", queryErr
	}
	return "", fmt.Errorf("%w: %.512s", ErrInvalid, err.Error())
}
