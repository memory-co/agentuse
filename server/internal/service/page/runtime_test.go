package page

import (
	"context"
	"testing"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestRuntime(t *testing.T) {
	s := Service{Now: time.Now}
	result, err := s.Render(t.Context(), sdk.User{}, sdk.RenderRequest{Source: `import {Page, Grid, Stat} from "@agentuse/ui"
 const Score=({n})=><Stat title={"score"+n} value={2*n}/>
 export default async function Report(){return <Page title="report"><Grid>{[1,2].map(n=><Score n={n}/>)}</Grid></Page>}`}, nil)
	if err != nil || result.Root.Children[0].Children[1].Value != "4" {
		t.Fatalf("%+v %v", result, err)
	}
	for _, src := range []string{`import tst from "/etc/passwd"; export default tst`, `export default <script/>`, `export default ()=>Function("return 42")()`, `export default ()=> (async()=>{}).constructor("return 42")()`, `export default ()=>std.loadFile("file")`, `export default function(){throw Error("failed")}`} {
		if _, err := s.Render(t.Context(), sdk.User{}, sdk.RenderRequest{Source: src}, nil); err == nil {
			t.Fatal(src)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := s.Render(ctx, sdk.User{}, sdk.RenderRequest{Source: "export default function(){while(true){}}"}, nil); err == nil {
		t.Fatal("infinite loop")
	}
}
