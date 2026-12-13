package protocol

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

// Check both sides of the device channel. A missing percentage isn't zero,
// and only an explicit empty list can clear a previous snapshot.
func ValidUsage(u *sdk.HarnessUsage) bool {
	if u == nil || u.Limits == nil || len(u.Limits) > 128 {
		return false
	}
	for _, limit := range u.Limits {
		p := limit.RemainingPercent
		if p == nil || math.IsNaN(*p) || *p < 0 || *p > 100 || strings.TrimSpace(limit.Name) == "" ||
			utf8.RuneCountInString(limit.Name) > 256 || utf8.RuneCountInString(limit.Group) > 256 {
			return false
		}
		if limit.ResetsAt != "" {
			if _, err := time.Parse(time.RFC3339, limit.ResetsAt); err != nil {
				return false
			}
		}
	}
	return true
}
