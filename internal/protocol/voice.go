package protocol

// Media is ephemeral. The Client replays task bindings from accepted
// events until it has received the corresponding message dispatch.
const TypeVoice = "voice"
const VoiceCapability = "voice-pcm24-v2"
const VoiceBytes = 960 // 20 ms of little-endian PCM16, mono, 24 kHz

type Voice struct {
	// End offset of the final transcript in the session journal. Zero for live media.
	Seq            int64  `json:"seq,omitempty"`
	Type           string `json:"type"`
	CallID         string `json:"call_id,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	RunID          string `json:"run_id,omitempty"`
	SessionID      string `json:"session_id,omitempty"`
	Audio          []byte `json:"audio,omitempty"`
	Role           string `json:"role,omitempty"`
	Text           string `json:"text,omitempty"`
	Message        string `json:"message,omitempty"`
	InputID        string `json:"input_id,omitempty"`
}

func (v Voice) ValidMedia() bool {
	return v.Type == "voice.audio" && len(v.Audio) == VoiceBytes
}
func VoiceFrame(id string, v Voice) Message {
	return Message{Type: TypeVoice, ID: id, Voice: &v}
}
