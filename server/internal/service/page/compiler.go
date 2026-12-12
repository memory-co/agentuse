package page

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/evanw/esbuild/pkg/api"
)

const MaxSource = 256 << 10

type compiler struct {
	mu    sync.Mutex
	cache map[[32]byte]string
}

// A virtual entry imports the default export. No import is resolved against
// the server filesystem, and the resulting code runs only in an isolated QuickJS instance.
func (c *compiler) compile(source string) (string, error) {
	if len(source) > MaxSource || !utf8.ValidString(source) || strings.TrimSpace(source) == "" {
		return "", ErrInvalid
	}
	key := sha256.Sum256([]byte(source))
	c.mu.Lock()
	defer c.mu.Unlock()
	if script, ok := c.cache[key]; ok {
		return script, nil
	}
	plugin := api.Plugin{Name: "modules", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
			if a.Path == "page.jsx" && a.Importer == "<stdin>" {
				return api.OnResolveResult{Path: a.Path, Namespace: "page"}, nil
			}
			if a.Path == "react" || a.Path == "react/jsx-runtime" || a.Path == "@agentuse/ui" || a.Path == "@agentuse/data" {
				return api.OnResolveResult{Path: a.Path, External: true}, nil
			}
			return api.OnResolveResult{}, fmt.Errorf("只支持 react、@agentuse/ui 和 @agentuse/data")
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "page"}, func(api.OnLoadArgs) (api.OnLoadResult, error) {
			return api.OnLoadResult{Contents: &source, Loader: api.LoaderJSX}, nil
		})
	}}
	result := api.Build(api.BuildOptions{Stdin: &api.StdinOptions{Contents: `import Root from "page.jsx"; mount(Root)`}, Bundle: true, Format: api.FormatCommonJS, JSX: api.JSXAutomatic, JSXImportSource: "react", Plugins: []api.Plugin{plugin}, LogLevel: api.LogLevelSilent, Supported: map[string]bool{"dynamic-import": false}, Target: api.ES2020})
	if len(result.Errors) > 0 {
		m := result.Errors[0]
		if m.Location != nil {
			return "", fmt.Errorf("%w: JSX %d:%d %s", ErrInvalid, m.Location.Line, m.Location.Column+1, m.Text)
		}
		return "", fmt.Errorf("%w: %s", ErrInvalid, m.Text)
	}
	script := string(result.OutputFiles[0].Contents)
	if len(script) > 1<<20 {
		return "", ErrInvalid
	}
	if c.cache == nil || len(c.cache) >= 32 {
		c.cache = make(map[[32]byte]string)
	}
	c.cache[key] = script
	return script, nil
}
