package agent

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

func TestValidateAvatar(t *testing.T) {
	photo := func(width, height int) string {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height)), nil); err != nil {
			t.Fatal(err)
		}
		return avatarJPEG + base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	valid := photo(128, 128)
	for _, avatar := range []string{"", "🚀", "👩🏽‍💻", "👨‍👩‍👦‍👦", "🏳️‍🌈", "🇨🇳", "Ⓜ️", "1️⃣", "❤️", valid} {
		if err := validateAvatar(avatar); err != nil {
			t.Errorf("valid avatar rejected: %.40s: %v", avatar, err)
		}
	}
	for _, avatar := range []string{
		"name", "🦊🦊", "🇬", "🚀text", "https://example.org/photo.jpg", "data:image/svg+xml,<svg/>",
		avatarJPEG + "???", avatarJPEG + "YWJj", valid + "\n", valid[:len(valid)-12],
		photo(129, 64), photo(64, 129), valid + strings.Repeat("A", 16384),
	} {
		if validateAvatar(avatar) == nil {
			t.Errorf("invalid avatar accepted: %.40s", avatar)
		}
	}
}
