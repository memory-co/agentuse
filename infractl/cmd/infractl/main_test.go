package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/memory-co/agentuse/infractl"
)

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AWS_PROFILE", "do-not-inherit")
	t.Setenv("AGENTUSE_PROVIDER_KEY", "do-not-inherit")
	const cli = `#!/bin/sh
[ -z "$AWS_PROFILE$AGENTUSE_PROVIDER_KEY" ] || exit 1
[ "$AWS_SECRET_ACCESS_KEY" = "mock-secret-X42" ] || exit 1
case "$*" in
 *mock-secret-X42*) exit 1;;
 *get-caller-identity*) echo '{"Account":"acct"}';;
 *describe-instances*) echo '{"Reservations":[{"Instances":[{"InstanceId":"vm","State":{"Name":"running"}}]}]}';;
 *list-tasks*) echo '{"taskArns":[]}';;
 *register-task-definition*) echo '{"taskDefinition":{"taskDefinitionArn":"td"}}';;
 *run-task*) echo '{"tasks":[{"taskArn":"task"}]}';;
 *tasks-running*) exit 0;;
 *) echo "$AWS_SECRET_ACCESS_KEY" >&2; exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "aws"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	profile := `{"provider":"aws","account":"acct","region":"us-east-1","authType":"access_key","credentials":{"accessKey":"ak","secretKey":"mock-secret-X42"}}`
	run := func(want string, args ...string) {
		t.Helper()
		out, err := execute(t.Context(), args, strings.NewReader(profile))
		raw, _ := json.Marshal(out)
		if err != nil || !strings.Contains(string(raw), want) || strings.Contains(string(raw), "mock-secret-X42") {
			t.Fatal(args, err, string(raw))
		}
	}
	run(infractl.Version, "info")
	run("machine", "capabilities", "aws")
	run("acct", "verify")
	run("Running", "list", "machine")
	run("vm", "get", "machine", "vm")
	file := filepath.Join(dir, "app.yaml")
	if err := os.WriteFile(file, []byte(`apiVersion: infra.agentuse.net/v1
kind: Container
metadata: {name: demo, revision: 2}
spec:
  providerOptions: {cluster: c, subnet: subnet, securityGroup: sg, executionRole: role}
  containers: [{name: app, image: registry/web}]
`), 0600); err != nil {
		t.Fatal(err)
	}
	run("task", "apply", "-f", file)
	for _, args := range [][]string{{"get", "machine", "missing"}, {"list", "database"}, {"regions"}, {"logs", "machine"}, {"list", "container", "extra"}} {
		if _, err := execute(t.Context(), args, strings.NewReader(profile)); err == nil || strings.Contains(err.Error(), "mock-secret-X42") {
			t.Fatal(args, err)
		}
	}
}

func TestStrictInput(t *testing.T) {
	for _, raw := range []string{`{"apiVersion":"old"}`, `{"profile":{"credentials":{"token":"mock-secret-X42"},"extra":true}}`, `{} {}`, strings.Repeat("x", infractl.MaxRequest+1)} {
		if _, err := execute(t.Context(), []string{"run"}, strings.NewReader(raw)); err == nil || strings.Contains(err.Error(), "mock-secret-X42") {
			t.Fatal(err)
		}
	}
}
