package protocol

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
)

var canonicalSN = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,126}[a-z0-9]$")

// CanonicalSN makes hardware serials safe as resource IDs. Preserve explicit
// provider IDs so an authorized installation can bind a discovered node.
func CanonicalSN(raw string, container bool) string {
	v := strings.ToLower(SerialNumber(raw))
	if v == "" {
		return ""
	}
	prefix := "machine-"
	if container {
		prefix = "container-"
	}
	for _, p := range []string{"machine-", "container-", "docker-", "podman-", "aliyun-", "aws-", "gcp-"} {
		if strings.HasPrefix(v, p) {
			if p == "machine-" && container || !container && (p == "container-" || p == "docker-" || p == "podman-") {
				return ""
			}
			prefix = p
			v = strings.TrimPrefix(v, p)
			break
		}
	}
	if v == "" {
		return ""
	}
	v = strings.ReplaceAll(v, "_", "-")
	if canonicalSN.MatchString(prefix + v) {
		return prefix + v
	}
	return fmt.Sprintf("%s%x", prefix, sha256.Sum256([]byte(v)))
}

func CloudSN(provider, account, scope, id string) string {
	// Account, region and instance names may each contain hyphens.
	return fmt.Sprintf("%s-%x", provider, sha256.Sum256([]byte(strings.Join([]string{provider, account, scope, id}, "\x00"))))
}
