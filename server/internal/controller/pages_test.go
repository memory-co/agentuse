package controller

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/asset"
)

func TestPageLifecycle(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	admin, token := e.user("author", sdk.RoleAdmin)
	_, reader := e.user("reader", sdk.RoleUser)
	ctx := t.Context()
	a, err := e.st.AssetService.Resolve(ctx, admin, "agentuse")
	if err != nil || a.Kind != "timeseries" || a.CurrentVersion != 1 {
		t.Fatal(a, err)
	}
	if err = e.st.AssetService.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	space, err := e.st.WorkspaceService.Create(ctx, admin.ID, "second")
	if err != nil {
		t.Fatal(err)
	}
	other, err := sdk.New(e.ts.URL, token).WithWorkspace(space.ID).ListAssets(ctx, "")
	if err != nil || len(other) != 1 || other[0].ID == a.ID || other[0].Code != "agentuse" {
		t.Fatal(other, err)
	}
	if err = e.st.AssetService.Delete(ctx, admin, a.ID); err == nil {
		t.Fatal("removed system asset")
	}
	if _, err = sdk.New(e.ts.URL, token).PublishAsset(ctx, "", a.ID, 1, sdk.AssetUpload{Filename: "data.json"}, strings.NewReader(`{"driver":"prometheus","url":"https://example.com"}`)); err == nil {
		t.Fatal("modified system asset")
	}
	req := func(user, method, path string, in, out any, want int) {
		t.Helper()
		err := sdk.New(e.ts.URL, user).Request(ctx, "", method, "/api/pages"+path, in, out)
		if want == 200 && err != nil || want != 200 && !sdk.IsStatus(err, want) {
			t.Fatalf("%s %s want %d: %v", method, path, want, err)
		}
	}
	const src = `import {Page,Stat,TimeSeries} from '@agentuse/ui'
 import {query} from '@agentuse/data'
 export default async () => {
   const rows=await query("agentuse","vector(21)")
   return <Page title="测试"><Stat title="Answer" value={rows[0].value*2}/><TimeSeries query="vector(5)"/></Page>
 }`
	input := sdk.PageInput{Name: "report", Title: "Report", Access: namespaceUse(), Source: src, Publish: true}
	var saved sdk.Page
	req(token, "POST", "", input, &saved, 200)
	if saved.Published != 1 {
		t.Fatal(saved)
	}
	var out sdk.PageRender
	req(reader, "GET", "/report/render?version=bad", nil, nil, 400)
	req(reader, "GET", "/report/render?format=png&width=20", nil, nil, 400)
	req(reader, "GET", "/report/render", nil, &out, 200)
	if len(out.Root.Children) != 2 || out.Root.Children[0].Value != "42" || len(out.Root.Children[1].Frames) == 0 {
		t.Fatal(out)
	}
	input.Source = `import {PageEmbed} from '@agentuse/ui';export default <PageEmbed name="report"/>`
	input.BaseVersion = 1
	input.Publish = false
	req(token, "PUT", "/report/source", input, &saved, 200)
	req(token, "PUT", "/report/source", input, nil, 409)
	req(reader, "GET", "/report/source?version=2", nil, nil, 404)
	req(reader, "POST", "/report/publish", sdk.PageRevision{Version: 2, BaseVersion: 2}, nil, 403)
	req(token, "POST", "/report/publish", sdk.PageRevision{Version: 2, BaseVersion: 2}, &saved, 200)
	req(token, "GET", "/report/render", nil, nil, 400)
	req(token, "POST", "/report/publish", sdk.PageRevision{Version: 1, BaseVersion: 2}, &saved, 200)
	req(reader, "POST", "/render", sdk.RenderRequest{Source: input.Source}, &out, 200)
	if out.Root.Title != "测试" {
		t.Fatal(out)
	}
	for format, magic := range map[string]string{"svg": "<svg", "png": "\x89PNG", "pdf": "%PDF"} {
		r, _ := http.NewRequest("GET", e.ts.URL+"/apis/agentuse.net/v1/namespaces/default/pages/report/render?format="+format, nil)
		r.Header.Set("Authorization", "Bearer "+reader)
		resp, err := e.ts.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !bytes.HasPrefix(b, []byte(magic)) {
			t.Fatalf("%s status %d %.100s", format, resp.StatusCode, b)
		}
	}
	req(reader, "DELETE", "/report", nil, nil, 403)
	req(token, "DELETE", "/report", nil, nil, 200)
	req(token, "GET", "/report/render", nil, nil, 404)
}

func TestPageExternalPrometheus(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	_, token := e.user("publisher", sdk.RoleUser)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" || r.FormValue("query") != "up" || r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Error("bad request")
		}
		io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"job":"test"},"value":[123,"17"]}]}}`)
	}))
	defer upstream.Close()
	c := sdk.New(e.ts.URL, token)
	ctx := t.Context()
	descriptor, _ := json.Marshal(map[string]string{"url": upstream.URL, "credential_ref": "reader", "driver": "prometheus"})
	a, err := c.PublishAsset(ctx, "", "", 0, sdk.AssetUpload{Filename: "prom.json", Kind: "timeseries", Code: "prom"}, bytes.NewReader(descriptor))
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.GetAssetVersion(ctx, "", a.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	body := sdk.RenderRequest{Source: `import {Stat} from "@agentuse/ui";export default <Stat datasource="prom" query="up"/>`}
	run := func(want int) {
		t.Helper()
		var out sdk.PageRender
		err := c.Request(ctx, "", "POST", "/api/pages/render", body, &out)
		if want == 200 {
			if err != nil || len(out.Root.Frames) != 1 {
				t.Fatal(out, err)
			}
		} else if !sdk.IsStatus(err, want) {
			t.Fatal(err)
		}
	}
	run(403)
	body.Assets = []sdk.AssetRef{{AssetID: a.ID, AssetVersion: 1}}
	run(403)
	e.st.AssetService.Engine.Grants = map[string]asset.Grant{a.ID: {SHA256: v.SHA256, CredentialRef: "reader", Queries: []string{"up"}, Secret: "test-secret", Insecure: true}}
	run(200)
	body.Source = strings.Replace(body.Source, "up", "other", 1)
	run(403)
}

func TestPageRunAccess(t *testing.T) {
	for _, assigned := range []bool{false, true} {
		f := attachmentEnv(t, 4096, 16384)
		ctx := t.Context()
		a, err := f.e.st.AssetService.Resolve(ctx, f.u, "agentuse")
		if err != nil {
			t.Fatal(err)
		}
		pins := []sdk.AssetRef{{AssetID: a.ID, AssetVersion: 1}}
		if assigned {
			var agent sdk.Agent
			runtime := sdk.AgentRuntime{DeviceID: f.d.ID, Harness: "claude"}
			f.e.req(f.token, "POST", "/api/agents", sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "dashboard", Manager: runtime, Executors: []sdk.AgentRuntime{runtime}, Assets: pins}}, &agent)
			f.agent = agent.ID
		}
		if _, err = f.e.st.ConversationService.SendMessage(ctx, f.u, f.conversation.ID, "chart", []string{f.agent}, nil, nil, ""); err != nil {
			t.Fatal(err)
		}
		msg, err := f.e.st.RunService.DispatchMessage(ctx, f.d)
		if err != nil {
			t.Fatal(err)
		}
		client := sdk.New(f.e.ts.URL, msg.Access.Token)
		run := uuid.NewString()
		source := sdk.RenderRequest{Source: `import {Stat} from "@agentuse/ui";export default <Stat query="vector(1)"/>`, Assets: pins}
		check := func(req sdk.RenderRequest, want int) {
			t.Helper()
			stream, e := client.RenderPage(ctx, req, "svg")
			if e == nil {
				stream.Close()
			}
			if want == 200 && e != nil || want != 200 && !sdk.IsStatus(e, want) {
				t.Fatalf("assigned=%t, want=%d got=%v", assigned, want, e)
			}
		}
		client.RunID = run
		input := sdk.PageInput{Name: "chart", Title: "Report", Source: source.Source, Publish: true}
		save := func(want int) sdk.Page {
			t.Helper()
			got, err := client.SavePage(ctx, input)
			if want == 200 && err != nil || want != 200 && !sdk.IsStatus(err, want) {
				t.Fatalf("save %s assigned=%t want %d got %+v %v", input.Name, assigned, want, got, err)
			}
			return got
		}
		save(403)
		check(source, 403)
		report := func(seq int64, kind string) {
			ev, _ := json.Marshal(map[string]any{"type": kind, "run_id": run, "input_id": "one", "text": "chart"})
			if e := f.e.st.ConversationService.ReportClientEvent(ctx, f.d.ID, protocol.ClientEvent{AccessToken: msg.Access.Token, ConversationID: f.conversation.ID, SessionID: "native", AgentID: f.agent, AgentVersionID: msg.AgentVersionID, Revision: "test", MessageID: msg.MessageID, Seq: seq, Event: ev}); e != nil {
				t.Fatal(e)
			}
		}
		report(1, "accepted")
		client.RunID = uuid.NewString()
		check(source, 403)
		save(403)
		client.RunID = run
		client.Source = &sdk.ConversationSource{ConversationID: uuid.NewString(), RunID: run}
		save(403)
		client.Source = nil
		input.Assets = pins
		save(403)
		input.Assets = nil
		input.Access = namespaceUse()
		save(403)
		input.Access = nil
		check(sdk.RenderRequest{Source: `import {PageEmbed} from "@agentuse/ui";export default <PageEmbed name="secret"/>`}, 403)
		if assigned {
			source.Assets = nil
			check(source, 200)
			p := save(200)
			if p.Owner != f.u.ID || p.ConversationID != f.conversation.ID || p.RunID != run || p.PagePath != "/default/pages/chart" || p.Shared || p.AccessRole != "owner" || p.Published != 1 {
				t.Fatal(p)
			}
			human := sdk.New(f.e.ts.URL, f.token)
			var src sdk.PageSource
			if err := human.Request(ctx, "", "GET", "/api/pages/chart/source", nil, &src); err != nil || len(src.Assets) != 1 || src.Assets[0] != pins[0] {
				t.Fatal(src, err)
			}
			if err := client.Request(ctx, "", "GET", "/api/pages/chart/source", nil, nil); err == nil {
				t.Fatal("execution read saved source")
			}
			input.BaseVersion = 1
			input.Access = []sdk.AccessGrant{{Subject: sdk.AccessSubject{Kind: "NamespaceMembers"}, Role: "viewer"}}
			save(403)
			input.Access = nil
			input.Publish = false
			if p = save(200); p.Version != 2 || p.Published != 1 || p.RunID != run {
				t.Fatal(p)
			}
			save(409)
			input.BaseVersion = 2
			p, err = human.SavePage(ctx, input)
			if err != nil || p.Version != 3 || p.ConversationID != f.conversation.ID || p.RunID != run {
				t.Fatal(p, err)
			}
			input.Name = "manual"
			input.BaseVersion = 0
			p, err = human.SavePage(ctx, input)
			if err != nil || p.ConversationID != "" || p.RunID != "" {
				t.Fatal(p, err)
			}
			input.BaseVersion = 1
			save(403)
			rows, err := client.ListPages(ctx)
			if err != nil || len(rows) != 1 || rows[0].Name != "chart" || rows[0].Version != 3 {
				t.Fatal(rows, err)
			}
		} else {
			check(source, 403)
			save(403)
			input.Source = `import {Stat} from "@agentuse/ui"; export default <Stat value={7}/>`
			input.Access = []sdk.AccessGrant{{Subject: sdk.AccessSubject{Kind: "NamespaceMembers"}, Role: "viewer"}}
			if p := save(200); p.ConversationID != f.conversation.ID || p.NamespaceRole != "viewer" {
				t.Fatal(p)
			}
		}
	}
}
