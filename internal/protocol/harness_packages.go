package protocol

// HarnessPackage is a selected immutable release on a device-authenticated channel.
type HarnessPackage struct {
	HarnessID string   `json:"harness_id,omitempty"`
	Name      string   `json:"name"`
	VersionID string   `json:"version_id"`
	Version   string   `json:"version"`
	Revision  string   `json:"revision"`
	SHA256    string   `json:"sha256"`
	SizeBytes int64    `json:"size_bytes"`
	Platforms []string `json:"platforms,omitempty"`
}
