package controller

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
)

func TestKubectlControlPlane(t *testing.T) {
	exe, err := exec.LookPath("kubectl")
	if err != nil {
		t.Skip("kubectl is not installed")
	}
	f := attachmentEnv(t, 1<<20, 2<<20)
	ts := httptest.NewTLSServer(f.e.ts.Config.Handler)
	defer ts.Close()
	dir := t.TempDir()
	config := dir + "/config"
	if err = os.WriteFile(config, []byte(fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: test
  cluster:
    server: %s
    insecure-skip-tls-verify: true
users:
- name: test
  user:
    token: %s
contexts:
- name: test
  context:
    cluster: test
    user: test
    namespace: default
current-context: test
`, ts.URL, f.token)), 0600); err != nil {
		t.Fatal(err)
	}
	_, admin := f.e.user("cluster-admin", sdk.RoleAdmin)
	run := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.Command(exe, append([]string{"--kubeconfig", config, "--cache-dir", dir + "/cache", "--request-timeout=5s"}, args...)...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, strings.NewReplacer(f.token, "[hidden]", admin, "[hidden]").Replace(string(out)))
		}
		return strings.TrimSpace(string(out))
	}
	const nodeManifest = `apiVersion: agentuse.net/v1
kind: Node
metadata:
  name: worker
spec:
  type: machine
  provider: manual
  ports:
    - name: http
      containerPort: 8080
`
	run(nodeManifest, "apply", "-f", "-")
	run(strings.Replace(nodeManifest, "8080", "9090", 1), "apply", "-f", "-")
	if got := run("", "get", "nodes.agentuse.net", "worker", "-o", "jsonpath={.spec.ports[0].containerPort}"); got != "9090" {
		t.Fatal(got)
	}
	run("", "delete", "nodes.agentuse.net", "worker", "--wait=false")
	const pageManifest = `apiVersion: agentuse.net/v1
kind: Page
metadata:
  name: weekly
spec:
  title: Weekly
  access:
    - subject: {kind: NamespaceMembers}
      role: user
  publish: true
  source: |
    import { Stat } from "@agentuse/ui"
    export default <Stat value={42}/>
`
	run(pageManifest, "apply", "-f", "-")
	run(strings.Replace(pageManifest, "42", "43", 1), "apply", "-f", "-")
	if got := run("", "get", "pages", "weekly", "-o", "jsonpath={.status.published}"); got != "2" {
		t.Fatal(got)
	}
	run("", "patch", "pages", "weekly", "--type=merge", "-p", `{"spec":{"access":[]}}`)
	if got := run("", "get", "pages", "weekly", "-o", "jsonpath={.status.version}/{.status.published}/{.spec.access}"); got != "2/2/[]" {
		t.Fatalf("grant-only patch must preserve page revisions and clear access, got %q", got)
	}
	run("", "delete", "pages", "weekly", "--wait=false")
	device := kube.DeviceName(f.d.ID)
	if !strings.Contains(run("", "api-resources"), "agents") {
		t.Fatal("missing resources")
	}
	if !strings.Contains(run("", "get", "ns"), "default") {
		t.Fatal("missing namespace")
	}
	if !strings.Contains(run("", "get", "devices", "-A"), device) {
		t.Fatal("missing device")
	}
	for _, scope := range []string{sdk.HarnessNamespace, sdk.HarnessPrivate} {
		run("", "patch", "device", device, "--type=merge", "-p", fmt.Sprintf(`{"spec":{"harnesses":{"claude":%q}}}`, scope))
		if got := run("", "get", "device", device, "-o", "jsonpath={.spec.harnesses.claude}"); got != scope {
			t.Fatal("harness scope", got)
		}
	}
	manifest := fmt.Sprintf(`apiVersion: agentuse.net/v1
kind: Agent
metadata:
  name: assistant
  labels:
    team: research
spec:
  displayName: Helper
  avatar: "🚀"
  access:
    - subject: {kind: NamespaceMembers}
      role: user
  manager:
    device: %s
    harness: claude
  executors:
    - device: %s
      harness: claude
  instructions: initial
`, device, device)
	for _, data := range []string{manifest, manifest, strings.Replace(manifest, "initial", "updated", 1)} {
		run(data, "apply", "-f", "-")
	}
	got := run("", "get", "ag", "-l", "team=research", "-o", "jsonpath={.items[0].status.version}:{.items[0].spec.instructions}:{.items[0].spec.avatar}")
	if got != "2:updated:🚀" {
		t.Fatal(got)
	}
	run("", "label", "agent", "assistant", "environment=test")
	run("", "annotate", "agent", "assistant", "owner=test")
	if got = run("", "get", "agent", "assistant", "-o", "yaml"); !strings.Contains(got, "owner: test") {
		t.Fatal(got)
	}
	_, other := f.e.user("member", sdk.RoleUser)
	var public kube.Object
	root := kube.Prefix + "/namespaces/default/"
	if f.e.req(other, "GET", root+"agents/assistant", nil, &public).StatusCode != 200 || public.Spec["avatar"] != "🚀" || public.Spec["instructions"] != nil || len(public.Meta.Annotations) > 0 {
		t.Fatal("private configuration exposed")
	}
	// Exercise the client-side apply merge with the real kubectl client.
	accessManifest := strings.Replace(manifest, "role: user", "role: viewer", 1)
	accessManifest = strings.Replace(accessManifest, "initial", "updated", 1)
	run(accessManifest, "apply", "-f", "-")
	if got := run("", "get", "ag", "assistant", "-o", "jsonpath={.status.version}:{.spec.access[0].role}"); got != "2:viewer" {
		t.Fatal(got)
	}
	run("", "patch", "agent", "assistant", "--type=merge", "-p", `{"spec":{"access":[]}}`)
	if f.e.code(other, "GET", root+"agents/assistant", nil) != 404 {
		t.Fatal("revoked agent visible")
	}
	run("", "delete", "agent", "assistant")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(config, []byte(strings.Replace(string(data), f.token, admin, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	run("", "create", "namespace", "blue-team")
	run("", "label", "namespace", "blue-team", "team=blue")
	run("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: blue-team\nspec:\n  itemCode: requirement\n  itemName: 需求\n", "apply", "-f", "-")
	if got = run("", "get", "namespace", "blue-team", "-o", "jsonpath={.spec.itemCode}"); got != "requirement" {
		t.Fatal(got)
	}
	for _, v := range []struct{ kind, spec, field, value string }{
		{"Item", "title: First\n  body: First", "title", "Next"},
		{"Device", "displayName: First", "displayName", "Next"},
	} {
		doc := fmt.Sprintf("apiVersion: agentuse.net/v1\nkind: %s\nmetadata:\n  name: sample\nspec:\n  %s\n", v.kind, v.spec)
		for _, data := range []string{doc, strings.ReplaceAll(doc, "First", "Next")} {
			run(data, "apply", "-n", "blue-team", "-f", "-")
		}
		if got = run("", "get", strings.ToLower(v.kind), "sample", "-n", "blue-team", "-o", "jsonpath={.spec."+v.field+"}"); got != v.value {
			t.Fatal(got)
		}
		if v.kind == "Item" {
			if got = run("", "get", "items", "-n", "blue-team", "-o", "jsonpath={.items[0].spec.body}"); got != "Next" {
				t.Fatal(got)
			}
		}
		run("", "delete", strings.ToLower(v.kind), "sample", "-n", "blue-team")
	}
}

func TestCloudDeviceIdentity(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 2<<20)
	root := kube.Prefix + "/namespaces/default/devices"
	path := root + "/" + kube.DeviceName(f.d.ID)
	var device kube.Object
	if f.e.req(f.token, "GET", path, nil, &device).StatusCode != 200 || device.Meta.UID != f.d.ID || device.Meta.Namespace != "default" || device.Status["setup_token"] != nil {
		t.Fatal("unexpected device projection")
	}
	var viaSDK kube.Object
	if err := sdk.New(f.e.ts.URL, f.token).Request(t.Context(), "", "GET", path, nil, &viaSDK); err != nil || viaSDK.Meta.UID != device.Meta.UID {
		t.Fatal("SDK resource read", err)
	}
	_, other := f.e.user("another-member", sdk.RoleUser)
	if f.e.code(other, "GET", path, nil) != 404 {
		t.Fatal("private device exposed")
	}
	if f.e.code(f.token, "GET", root+"?watch=true", nil) != 405 {
		t.Fatal("watch is unavailable")
	}
	if f.e.code(f.token, "GET", kube.Prefix+"/namespaces/not-joined/devices", nil) != 404 {
		t.Fatal("namespace membership required")
	}
	if f.e.req(f.token, "PATCH", path, "{}", nil, "Content-Type", "application/apply-patch+yaml").StatusCode != 415 {
		t.Fatal("SSA should be rejected")
	}
	var updated kube.Object
	if f.e.req(f.token, "PATCH", path, `{"spec":{"displayName":"edited"}}`, &updated, "Content-Type", "application/merge-patch+json").StatusCode != 200 || updated.Spec["displayName"] != "edited" {
		t.Fatal("update failed")
	}
	if f.e.code(f.token, "DELETE", path, `{"preconditions":{"uid":"different-device"}}`) != 409 {
		t.Fatal("failed to enforce delete precondition")
	}
	if f.e.code(f.token, "PUT", path, device) != 409 {
		t.Fatal("stale resource version accepted")
	}
	var reset sdk.Device
	if f.e.req(f.token, "POST", path+"/reset", nil, &reset).StatusCode != 200 || reset.ID != f.d.ID {
		t.Fatal("wrong reset target")
	}
}
