package cli

import (
	"strings"
	"testing"
)

func TestContextHelpOnlyAdvertisesExecutionTools(t *testing.T) {
	t.Setenv("AGENTUSE_CONTEXT", "")
	t.Setenv("AGENTUSE_CONTEXT_RUN", "")
	var code int
	out, stderr := capture(t, func() { code = ContextMain([]string{"--help"}) })
	if code != 0 {
		t.Fatal(code, stderr)
	}
	help := out + stderr
	for _, expected := range []string{"agentuse harness context status", "agentuse harness context page help", "agentuse harness context port help", "agentuse harness context attachment list", "agentuse harness context attachment download PATH", "agentuse harness context attachment upload FILE"} {
		if !strings.Contains(help, expected) {
			t.Fatal("missing execution tool", expected)
		}
	}
	for _, management := range []string{"agentuse harness context input", "register", "daemon", "user create", "--path", "--run", "--server", "--token", "attachment read", "FILE_ID"} {
		if strings.Contains(help, management) {
			t.Fatal("management option exposed", management)
		}
	}
	out, stderr = capture(t, func() { code = Harness([]string{"context", "--help"}) })
	if code != 0 || !strings.Contains(out+stderr, "--path") || !strings.Contains(out+stderr, "enter") {
		t.Fatal(code, out, stderr)
	}
}
func TestContextRequiresBindingAndRejectsScopeOverride(t *testing.T) {
	t.Setenv("AGENTUSE_CONTEXT", "")
	var code int
	_, stderr := capture(t, func() { code = ContextMain([]string{"status"}) })
	if code != 1 || !strings.Contains(stderr, "未进入执行上下文") {
		t.Fatal(code, stderr)
	}
	for _, args := range [][]string{{"input"}, {"--path", "/other", "status"}, {"--run", "other", "status"}, {"--server", "https://other", "status"}, {"register"}, {"enter"}, {"work", "new"}, {"attachments"}, {"attachment", "at_old"}, {"attachment", "read", "at_old"}, {"attachment", "download"}, {"attachment", "download", "first.txt", "second.txt"}} {
		capture(t, func() { code = ContextMain(args) })
		if code != 2 {
			t.Fatal("bound command accepted a management operation", args, code)
		}
	}
	capture(t, func() { code = Main([]string{"attachment", "help"}) })
	if code != 2 {
		t.Fatal("top-level attachment command retained")
	}
	capture(t, func() { code = Main([]string{"work", "help"}) })
	if code != 2 {
		t.Fatal("work command retained by client")
	}
	capture(t, func() { code = Main([]string{"session", "help"}) })
	if code != 2 {
		t.Fatal("session alias retained")
	}
	for _, args := range [][]string{{"conversation", "read", "--session", "old"}, {"attachment", "list", "--session", "old"}} {
		capture(t, func() { code = Main(args) })
		if code != 2 {
			t.Fatal("old conversation flag retained", args, code)
		}
	}
	out, stderr := capture(t, func() { code = Main([]string{"conversation", "help"}) })
	if code != 0 || !strings.Contains(out, "agentuse client conversation") {
		t.Fatal(code, out, stderr)
	}
}

func TestContextConversationRejectsRemovedWaitCommand(t *testing.T) {
	t.Setenv("AGENTUSE_CONTEXT", "")
	var code int
	out, stderr := capture(t, func() { code = ContextMain([]string{"conversation", "help"}) })
	if code != 0 || strings.Contains(out+stderr, "conversation wait") || !strings.Contains(out+stderr, "end this run immediately") {
		t.Fatal(code, out, stderr)
	}
	for _, args := range [][]string{{"conversation", "wait", "child"}, {"conversation", "wait", "child", "--round", "1", "--timeout", "5m"}} {
		_, stderr = capture(t, func() { code = ContextMain(args) })
		if code != 2 || !strings.Contains(stderr, "未知 conversation 命令 wait") {
			t.Fatal("removed bound command accepted", code, stderr)
		}
		_, stderr = capture(t, func() { code = Harness(append([]string{"context"}, args...)) })
		if code != 2 || !strings.Contains(stderr, "未知 conversation 命令 wait") {
			t.Fatal("removed human context command accepted", code, stderr)
		}
	}
}

func TestContextPortRequiresExecutionAndValidTTL(t *testing.T) {
	t.Setenv("AGENTUSE_CONTEXT", "")
	for _, args := range []string{"open 0 --node id", "open 7788", "open 7788 --node id --ttl 0", "open 7788 --node id --ttl 1441", "open 7788 --device other", "list --conversation other", "close"} {
		var code int
		capture(t, func() { code = ContextMain(strings.Fields("port " + args)) })
		if code != 2 {
			t.Fatal(args, code)
		}
	}
	for _, args := range []string{"open 7788 --node id --name test --ttl 60", "list", "close id"} {
		var code int
		_, stderr := capture(t, func() { code = ContextMain(strings.Fields("port " + args)) })
		if code != 1 || !strings.Contains(stderr, "未进入执行上下文") {
			t.Fatal(args, code, stderr)
		}
	}
}

func TestContextPageHelpAndScope(t *testing.T) {
	t.Setenv("AGENTUSE_CONTEXT", "")
	var code int
	out, stderr := capture(t, func() { code = ContextMain([]string{"page", "help"}) })
	if code != 0 || !strings.Contains(out, "agentuse harness context page save") || !strings.Contains(out, "agentuse harness context page list") || strings.Contains(out, "AGENTUSE_TOKEN") {
		t.Fatal(code, out, stderr)
	}
	t.Setenv("AGENTUSE_CONTEXT", "context.json")
	for _, args := range [][]string{
		{"page", "list", "--workspace", "another"},
		{"page", "save", "report.jsx", "--name", "report", "--title", "Report", "--asset", "other@1"},
		{"page", "render", "stored", "--output", "out.png"},
		{"page", "save", "report.jsx", "--name", "report", "--title", "Report", "--conversation", "other"},
	} {
		capture(t, func() { code = ContextMain(args) })
		if code != 2 {
			t.Errorf("expected usage error for %v, got %d", args, code)
		}
	}
}

func TestContextItemCreateStaysInCurrentConversation(t *testing.T) {
	t.Setenv("AGENTUSE_CONTEXT", "")
	var code int
	out, stderr := capture(t, func() { code = ContextMain([]string{"item", "help"}) })
	if code != 0 || !strings.Contains(out, "agentuse harness context item create --title") {
		t.Fatal(code, out, stderr)
	}
	for _, args := range [][]string{
		{"item", "create", "body"},
		{"item", "create", "--title", "title"},
		{"item", "create", "--title", "title", "--", " "},
		{"item", "create", "--conversation", "another", "--title", "title", "--", "body"},
	} {
		capture(t, func() { code = ContextMain(args) })
		if code != 2 {
			t.Errorf("expected usage error for %v, got %d", args, code)
		}
	}
	_, stderr = capture(t, func() {
		code = ContextMain([]string{"item", "create", "--title", "title", "--", "- objective\n- next step"})
	})
	if code != 1 || !strings.Contains(stderr, "未进入执行上下文") {
		t.Fatal(code, stderr)
	}
}
