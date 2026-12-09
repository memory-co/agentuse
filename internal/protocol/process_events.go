package protocol

const (
	EventPrettyTrace     = "pretty.trace"
	EventThinkingProcess = "thinking.process"
)

func IsProcessEvent(kind string) bool {
	return kind == EventPrettyTrace || kind == EventThinkingProcess
}
