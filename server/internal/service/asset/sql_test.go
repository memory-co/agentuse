package asset

import (
	"testing"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestSQLParametersAndTimeRange(t *testing.T) {
	q := sdk.DataQuery{Query: "SELECT n FROM events WHERE $__timeFilter(created_at) AND region=$region", From: 1, To: 20, Params: map[string]string{"region": "a' OR 'x'='x"}}
	for mysql, want := range map[bool]string{
		true:  "SELECT n FROM events WHERE (created_at BETWEEN ? AND ?) AND region=?",
		false: "SELECT n FROM events WHERE (created_at BETWEEN $1 AND $2) AND region=$3",
	} {
		got, args, err := bindSQL(q, mysql)
		if err != nil || got != want || len(args) != 3 || args[0] != time.Unix(1, 0).UTC() || args[1] != time.Unix(20, 0).UTC() || args[2] != q.Params["region"] {
			t.Fatalf("%q %v %v", got, args, err)
		}
	}
	for _, query := range []string{"DELETE FROM events", "SELECT 1; SELECT 2", "SELECT $unknown", "SELECT $__timeFilter(a+b)"} {
		if _, _, err := bindSQL(sdk.DataQuery{Query: query}, false); err == nil {
			t.Fatal(query)
		}
	}
}
