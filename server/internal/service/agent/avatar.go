package agent

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image/jpeg"
	"regexp"
	"strings"
)

// Only small thumbnails travel with the version. Never fetch remote images or
// accept executable image formats. The web picker crops before uploading.
const (
	avatarJPEG     = "data:image/jpeg;base64,"
	maxAvatarBytes = 12 << 10
	maxAvatarEdge  = 128
)

// A single emoji can include skin tones, joiners, a flag or a keycap.
const (
	emojiBase = `[\x{1F300}-\x{1FAFF}\x{2300}-\x{23FF}\x{25AA}-\x{27BF}\x{2B05}-\x{2B55}©®‼⁉™ℹ↔-↙↩↪Ⓜ⤴⤵〰〽㊗㊙🀄🃏🅰-🆚🈁-🉑]`
	emojiPart = emojiBase + `\x{FE0F}?[\x{1F3FB}-\x{1F3FF}]?`
)

var avatarEmoji = regexp.MustCompile(`^(?:` + emojiPart + `(?:\x{200D}` + emojiPart + `)*|[\x{1F1E6}-\x{1F1FF}]{2}|[0-9#*]\x{FE0F}?\x{20E3}|🏴[\x{E0061}-\x{E007A}]{5}\x{E007F})$`)

func validateAvatar(value string) error {
	if value == "" || (len(value) <= 64 && avatarEmoji.MatchString(value)) {
		return nil
	}
	invalid := errors.New("avatar must be one emoji or a JPEG thumbnail up to 128×128 and 12 KiB")
	encoded, ok := strings.CutPrefix(value, avatarJPEG)
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(maxAvatarBytes) || strings.ContainsAny(encoded, "\r\n") {
		return invalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return invalid
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxAvatarEdge || cfg.Height > maxAvatarEdge {
		return invalid
	}
	if _, err := jpeg.Decode(bytes.NewReader(raw)); err != nil {
		return invalid
	}
	return nil
}
