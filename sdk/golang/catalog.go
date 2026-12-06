package agentuse

type TokenActivity struct {
	Day    int64  `json:"day"`
	Input  *int64 `json:"input_tokens" nullable:"true"`
	Output *int64 `json:"output_tokens" nullable:"true"`
}

type ExploreOverview struct {
	Conversations map[string]int64 `json:"conversations"`
	Activity      []TokenActivity  `json:"activity" nullable:"false"`
}

type ModelUsage struct {
	Model      string   `json:"model"`
	Harness    string   `json:"harness"`
	Runs       int64    `json:"runs"`
	Failures   int64    `json:"failures"`
	LastFailed int64    `json:"last_failed,omitempty"`
	Mine       bool     `json:"mine"`
	Agents     []string `json:"agents" nullable:"false"`
	Usage      RunUsage `json:"usage"`
}
