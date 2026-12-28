package local

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// NormalizeHook is shared by the CLI and HTTP transports. Raw text is never persisted.
func NormalizeHook(host, kind, source, session, prompt string) Event {
	ev := Event{Host: host, Kind: kind, Source: source}
	switch ev.Source {
	case "startup", "compact", "resume", "clear", "fork":
	default:
		ev.Source = ""
	}
	if session != "" {
		sum := sha256.Sum256([]byte(session))
		ev.Slot = hex.EncodeToString(sum[:])
	}
	p := strings.ToLower(prompt)
	ev.Relevant = strings.Contains(p, "cache key")
	for _, style := range []string{"camelcase", "kebab-case", "snake_case", "pascalcase"} {
		if strings.Contains(p, style) {
			ev.Override = true
		}
	}
	return ev
}
