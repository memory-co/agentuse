package controller

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestResourceSavedViews(t *testing.T) {
	e := newEnv(t, Config{})
	owner, token := e.user("creator", sdk.RoleUser)
	_, other := e.user("reader", sdk.RoleUser)
	const base = "/api/workspaces/default/views"
	for _, tc := range []struct{ kind, field, value, invalid string }{
		{"asset", "kind", "skill", "harness"},
		{"page", "status", "published", "kind"},
		{"device", "status", "online", "kind"},
		{"node", "status", "pending", "kind"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			path := base + "?kind=" + tc.kind
			check := func(user string, want ...sdk.View) {
				t.Helper()
				var got []sdk.View
				if code := e.req(user, "GET", path, nil, &got).StatusCode; code != 200 || len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
					t.Fatalf("views %d %+v, want %+v", code, got, want)
				}
			}
			check(token)
			check(other)
			save := func(name string, shared bool) sdk.View {
				t.Helper()
				var v sdk.View
				input := sdk.SaveView{Kind: tc.kind, Name: name, Public: shared, Config: json.RawMessage(`{"filters":[[{"field":"` + tc.field + `","value":"` + tc.value + `"}]]}`)}
				if code := e.req(token, "POST", base, input, &v).StatusCode; code != 201 || v.Kind != tc.kind || v.Key == "" || v.Owner != owner.ID || v.Public != shared || v.Name != name || string(v.Config) != string(input.Config) {
					t.Fatal(code, v)
				}
				return v
			}
			own, shared := save("Mine", false), save("Shared", true)
			check(token, own, shared)
			check(other, shared)
			endpoint := base + "/" + shared.Key
			if e.code(other, "DELETE", endpoint, nil) != 404 || e.code(other, "PATCH", endpoint, `{"filters":[]}`) != 404 {
				t.Fatal("member modified another user's view")
			}
			for _, bad := range []string{`{"filters":null}`, `{"filters":[[]]}`, `{"filters":[[{"field":"` + tc.invalid + `","value":"skill"}]]}`, `{"filters":[[{"field":"` + tc.field + `","value":"wrong"}]]}`} {
				if e.code(token, "POST", base, `{"kind":"`+tc.kind+`","name":"bad","config":`+bad+`}`) != 400 || e.code(token, "PATCH", endpoint, bad) != 400 {
					t.Errorf("accepted %s", bad)
				}
			}
			check(other, shared)
			for _, config := range []string{`{"filters":[[{"field":"access","value":"namespace"}]]}`, `{"filters":[]}`} {
				var updated sdk.View
				shared.Config = json.RawMessage(config)
				if code := e.req(token, "PATCH", endpoint, config, &updated).StatusCode; code != 200 || !reflect.DeepEqual(updated, shared) {
					t.Fatal(code, updated)
				}
				check(other, shared)
			}
			if e.code(token, "DELETE", endpoint, nil) != 204 {
				t.Fatal("delete failed")
			}
			check(token, own)
			check(other)
		})
	}
}

func TestResourceViewFilteringPreservesAccess(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	e := f.e
	ctx := context.Background()
	member, token := e.user("reader", sdk.RoleUser)
	const base = "/api/workspaces/default/"
	newDevice := func(user, name string, access []sdk.AccessGrant) sdk.Device {
		d, err := e.st.ClientService.CreateConfiguredDevice(ctx, user, sdk.CreateDeviceRequest{Name: name, Access: access})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	shared := newDevice(f.u.ID, "public", namespaceUse())
	own := newDevice(member.ID, "my-device", []sdk.AccessGrant{})
	var detail sdk.Device
	if code := e.req(token, "GET", base+"devices/"+shared.ID, nil, &detail).StatusCode; code != 200 || detail.ID != shared.ID || detail.SetupToken != "" || detail.SetupCommand != "" {
		t.Fatal(code, detail.ID)
	}
	if e.code(token, "GET", base+"devices/"+f.d.ID, nil) != 404 {
		t.Fatal("private device exposed")
	}
	api := sdk.New(e.ts.URL, f.token)
	publish := func(kind string, access []sdk.AccessGrant, content string) string {
		a, err := api.PublishAsset(ctx, "", "", 0, sdk.AssetUpload{Filename: "file", Kind: kind, Access: access}, strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	file := publish("file", namespaceUse(), "shared")
	repo := publish("repository", namespaceUse(), `{"url":"https://git.example.com/team/project"}`)
	private := publish("file", nil, "private")
	attachment, err := api.UploadAttachment(ctx, "", f.conversation.ID, "test.txt", strings.NewReader("test"))
	if err != nil {
		t.Fatal(err)
	}
	var collected sdk.Asset
	if err := api.Request(ctx, "", "POST", "/api/assets", sdk.CreateAsset{Kind: "file", ConversationID: f.conversation.ID, AttachmentID: attachment.ID}, &collected); err != nil {
		t.Fatal(err)
	}
	check := func(user, kind, filters string, want ...string) {
		t.Helper()
		var rows []struct {
			ID string `json:"id"`
		}
		code := e.req(user, "GET", base+kind+"?filters="+url.QueryEscape(filters), nil, &rows).StatusCode
		if code != 200 || len(rows) != len(want) {
			t.Fatalf("%s %s = %d %v want %v", kind, filters, code, rows, want)
		}
		set := map[string]bool{}
		for _, row := range rows {
			set[row.ID] = true
		}
		for _, id := range want {
			if !set[id] {
				t.Fatalf("missing %s in %v", id, rows)
			}
		}
	}
	check(token, "devices", `[[{"field":"status","value":"pending"},{"field":"user_id","value":"`+f.u.ID+`"}]]`, shared.ID)
	check(token, "devices", `[[{"field":"access","value":"private"}],[{"field":"status","value":"online"}]]`, own.ID)
	check(f.token, "devices", `[[{"field":"status","value":"online"}]]`, f.d.ID)
	check(token, "assets", `[[{"field":"kind","value":"file"},{"field":"owner","value":"`+f.u.ID+`"}],[{"field":"access","value":"private"}]]`, file, collected.ID)
	check(token, "assets", `[[{"field":"kind","value":"file"}],[{"field":"kind","value":"repository"}]]`, file, repo, collected.ID)
	check(f.token, "assets", `[[{"field":"access","value":"conversation"}]]`, collected.ID)
	check(f.token, "assets", `[[{"field":"access","value":"private"}]]`, private)
	for _, kind := range []string{"assets", "devices", "pages"} {
		for _, bad := range []string{"null", "[[]]", "{}", "", `[[{"field":"access","value":"bad"}]]`, `[[{"field":"harness","value":"x"}]]`, "[]&filters=[]"} {
			if e.code(token, "GET", base+kind+"?filters="+bad, nil) != 400 {
				t.Errorf("accepted %s %q", kind, bad)
			}
		}
	}
}

func TestPageViewsPreserveAccess(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	owner, token := e.user("author", sdk.RoleUser)
	_, reader := e.user("reader", sdk.RoleUser)
	const base = "/api/workspaces/default/pages"
	for _, name := range []string{"private", "shared", "draft"} {
		in := sdk.PageInput{Name: name, Title: name, Source: `export default "OK"`, Access: namespaceUse(), Publish: name != "draft"}
		if name == "private" {
			in.Access = nil
		}
		if code := e.code(token, "POST", base, in); code != 201 {
			t.Fatalf("create %s: %d", name, code)
		}
	}
	check := func(user, raw, want string) {
		t.Helper()
		var got []sdk.Page
		if code := e.req(user, "GET", base+"?filters="+url.QueryEscape(raw), nil, &got).StatusCode; code != 200 || len(got) != 1 || got[0].Name != want {
			t.Fatalf("filter %s: %d %+v, want %s", raw, code, got, want)
		}
	}
	check(token, `[[{"field":"owner","value":"`+owner.ID+`"},{"field":"status","value":"published"},{"field":"access","value":"namespace"}]]`, "shared")
	check(token, `[[{"field":"status","value":"draft"}]]`, "draft")
	check(token, `[[{"field":"access","value":"private"}]]`, "private")
	check(reader, `[[{"field":"access","value":"shared"}]]`, "shared")
	check(reader, `[[{"field":"access","value":"private"}],[{"field":"access","value":"namespace"}]]`, "shared")
	for _, name := range []string{"private", "draft"} {
		if code := e.code(reader, "GET", base+"/"+name, nil); code != 404 {
			t.Fatalf("read %s: %d", name, code)
		}
	}
	var detail sdk.Page
	if code := e.req(reader, "GET", base+"/shared", nil, &detail).StatusCode; code != 200 || detail.Name != "shared" || detail.Published != 1 {
		t.Fatal(code, detail)
	}
}
