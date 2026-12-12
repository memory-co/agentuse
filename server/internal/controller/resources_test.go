package controller

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	deviceservice "github.com/memory-co/agentuse/server/internal/service/device"
)

func zipSkill(t *testing.T, text string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("SKILL.md")
	f.Write([]byte("---\nname: review\ndescription: Review tools\n---\n" + text))
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestSkillAssetAndAssignedDeviceDownload(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	ctx := context.Background()
	u, token := e.user("alice", agentuse.RoleUser)
	_, otherToken := e.user("bob", agentuse.RoleUser)
	c := agentuse.New(e.ts.URL, token)
	data := zipSkill(t, "v1")
	skill, err := c.PublishAsset(ctx, "", "", 0, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if skill.CurrentVersion != 1 || skill.Kind != "skill" || skill.Name == "" {
		t.Fatal(skill)
	}
	other := agentuse.New(e.ts.URL, otherToken)
	if _, err = other.GetAssetVersion(ctx, "", skill.ID, skill.CurrentVersion); !agentuse.IsStatus(err, 404) {
		t.Fatal("other user read skill", err)
	}
	d, err := e.st.DeviceService.CreateDevice(ctx, u.ID, "assigned")
	if err != nil {
		t.Fatal(err)
	}
	d, _, err = enrollDevice(t, e.st, d.SetupToken, "")
	key := "dk_retired"
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.st.DeviceService.DeviceConnected(ctx, d, []deviceservice.ReportedHarness{{Name: "codex"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.st.DeviceService.SetDeviceHarnessEnabled(ctx, u, d.ID, "codex", true); err != nil {
		t.Fatal(err)
	}
	device := agentuse.New(e.ts.URL, key)
	if _, err = device.DownloadAssetVersion(ctx, "", skill.ID, skill.CurrentVersion); !agentuse.IsStatus(err, 401) {
		t.Fatal("unassigned package downloaded", err)
	}
	a, err := c.CreateAgent(ctx, "", agentuse.CreateAgentRequest{ID: "reviewer", AgentConfig: agentuse.AgentConfig{Name: "Reviewer", Instructions: "fixed", Assets: []agentuse.AssetRef{{AssetID: skill.ID, AssetVersion: skill.CurrentVersion}}, Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: "codex"}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: "codex"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = device.GetAgentVersion(ctx, "", a.ID, a.CurrentVersionID); !agentuse.IsStatus(err, 401) {
		t.Fatal("device read an unassigned Agent version", err)
	}
	if _, err = device.GetAssetVersion(ctx, "", skill.ID, skill.CurrentVersion); !agentuse.IsStatus(err, 401) {
		t.Fatal("device read unassigned skill metadata", err)
	}
	_, _, err = e.st.ConversationService.CreateConversation(ctx, u, "", "", "test", []string{a.ID}, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.st.RunService.DispatchMessage(ctx, d)
	if err != nil || p.AgentVersionID != a.CurrentVersionID {
		t.Fatal(p, err)
	}
	device.Token = p.Access.Token
	key = p.Access.Token
	fixed, err := device.GetAgentVersion(ctx, "", a.ID, p.AgentVersionID)
	if err != nil || fixed.Instructions != "fixed" || len(fixed.Assets) != 1 || fixed.Assets[0].AssetVersion != skill.CurrentVersion {
		t.Fatal("fixed configuration unavailable before accepted", fixed, err)
	}
	meta, err := device.GetAssetVersion(ctx, "", skill.ID, skill.CurrentVersion)
	if err != nil || meta.SHA256 == "" || meta.SizeBytes != int64(len(data)) {
		t.Fatal("assigned skill metadata unavailable", meta, err)
	}
	if code := e.req(key, "GET", "/api/agents/"+a.ID+"/versions/"+p.AgentVersionID, nil, nil, actAsHeader, u.ID).StatusCode; code != 403 {
		t.Fatal("device impersonation permitted", code)
	}
	stream, err := device.DownloadAssetVersion(ctx, "", skill.ID, skill.CurrentVersion)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(stream)
	stream.Close()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("package changed", err)
	}
	if _, err = c.PublishAsset(ctx, "", skill.ID, 999, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(data)); !agentuse.IsStatus(err, 409) {
		t.Fatal("skill conflict", err)
	}
	next, err := c.PublishAsset(ctx, "", skill.ID, skill.CurrentVersion, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(zipSkill(t, "v2")))
	if err != nil || next.CurrentVersion != 2 {
		t.Fatal(next, err)
	}
	if _, err = device.DownloadAssetVersion(ctx, "", skill.ID, next.CurrentVersion); !agentuse.IsStatus(err, 404) {
		t.Fatal("device downloaded unassigned version", err)
	}
	preview := "/api/assets/" + skill.ID + "/versions/"
	if e.code(key, "GET", preview+"1/preview/zip", nil) != 200 ||
		e.code(key, "GET", preview+"2/preview", nil) != 404 ||
		e.code(key, "GET", preview+"2/preview/zip", nil) != 404 {
		t.Fatal("asset preview must honor the same execution binding as download")
	}
	if err = c.DeleteAsset(ctx, "", skill.ID); err != nil {
		t.Fatal(err)
	}
	stream, err = device.DownloadAssetVersion(ctx, "", skill.ID, skill.CurrentVersion)
	if err != nil {
		t.Fatal("deleted identity broke in-flight resource", err)
	}
	stream.Close()
	vs, err := c.ListAgentVersions(ctx, "", a.ID)
	if err != nil || len(vs) != 1 || vs[0].Assets[0].AssetVersion != skill.CurrentVersion {
		t.Fatal(vs, err)
	}
	if code := e.code(token, "PATCH", "/api/agents/"+a.ID, map[string]string{"name": "mutated"}); code != http.StatusMethodNotAllowed {
		t.Fatal("mutable agent route retained", code)
	}
}

func TestConversationFilesUseOwnNamespaceAndCleanup(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	ctx := context.Background()
	u, token := e.user("files", agentuse.RoleUser)
	_, other := e.user("other", agentuse.RoleUser)
	ss, _, err := e.st.ConversationService.CreateConversation(ctx, u, "", "files", "", nil, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + ss.ID + "/files/inputs/data.txt"
	if code := e.code(token, "PUT", path, "hello"); code != 204 {
		t.Fatal(code)
	}
	if code := e.code(other, "GET", path, nil); code != 200 {
		t.Fatal("workspace file read", code)
	}
	if code := e.code(other, "PUT", path, "denied"); code != 404 {
		t.Fatal("nonparticipant file write", code)
	}
	req, _ := http.NewRequest("GET", e.ts.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "hello" {
		t.Fatal(resp.StatusCode, string(body))
	}
	if err = e.st.Files.Put(ctx, "skills", "retained/version/skill.zip", bytes.NewReader([]byte("retained")), true); err != nil {
		t.Fatal(err)
	}
	if code := e.code(token, "DELETE", "/api/conversations/"+ss.ID, nil); code != 204 {
		t.Fatal(code)
	}
	rows, err := e.st.Files.List(ctx, "conversations", ss.ID)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	stream, _, err := e.st.Files.Get(ctx, "skills", "retained/version/skill.zip")
	if err != nil {
		t.Fatal("conversation deletion touched skills", err)
	}
	stream.Close()
}
