package controller

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/service/metric"
)

func TestDeviceMetricScope(t *testing.T) {
	e := newEnv(t, Config{})
	alice, owner := e.user("alice", sdk.RoleUser)
	bob, member := e.user("bob", sdk.RoleUser)
	a, b := e.deviceWith(alice, "claude"), e.deviceWith(bob, "claude")
	now := time.Now().Truncate(time.Second)
	for id, v := range map[string]float64{a.ID: 3, b.ID: 7} {
		if err := e.st.MetricService.Record(t.Context(), metric.Sample{Name: "agentuse_device_load1", Labels: map[string]string{"device_id": id}, Value: v, Timestamp: now}); err != nil {
			t.Fatal(err)
		}
	}
	e.st.MetricService.Close()
	base := kube.Prefix + "/namespaces/default/metrics/"
	query := url.Values{"query": {"sum(agentuse_device_load1)"}}.Encode()
	if status := e.code("", "GET", base+"query?"+query, nil); status != 401 {
		t.Fatal("unauthenticated", status)
	}
	check := func(token, want string) {
		t.Helper()
		var resp struct{ Data metric.Result }
		if status := e.req(token, "GET", base+"query?"+query, nil, &resp).StatusCode; status != 200 || !strings.Contains(string(resp.Data.Value), `,"`+want+`"]`) {
			t.Fatal(status, string(resp.Data.Value))
		}
	}
	check(owner, "3")
	check(member, "7")
	if err := sdk.New(e.ts.URL, owner).UpdateDeviceVisibility(t.Context(), "", a.ID, sdk.DeviceVisibilityWorkspace); err != nil {
		t.Fatal(err)
	}
	check(member, "10")
	var result struct {
		Data struct {
			ResultType string
			Result     json.RawMessage
		}
	}
	form := query + "&start=" + strconv.FormatInt(now.Unix()-60, 10) + "&end=" + strconv.FormatInt(now.Unix(), 10) + "&step=15s"
	if status := e.req(member, "POST", base+"query_range", form, &result, "Content-Type", "application/x-www-form-urlencoded").StatusCode; status != 200 || result.Data.ResultType != "matrix" || !strings.Contains(string(result.Data.Result), `,"10"]`) {
		t.Fatal("range", status, result.Data)
	}
	if status := e.code(member, "GET", base+"query_range?"+query, nil); status != 400 {
		t.Fatal("missing range", status)
	}
	if status := e.code(member, "GET", base+"query?query=(", nil); status != 422 {
		t.Fatal("invalid expression", status)
	}
}
