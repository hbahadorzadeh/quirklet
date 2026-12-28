package local

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// HookDiagnostic is deliberately limited to fixed labels and wall-clock time.
// No input, session ID, paths, response body, or raw error is persisted.
type HookDiagnostic struct {
	Host   string    `json:"host"`
	Event  string    `json:"event"`
	Result string    `json:"result"`
	At     time.Time `json:"at"`
}

var diagnosticHosts = []string{"codex", "claude", "codex-mcp"}
var diagnosticEvents = []string{"connection", "invocation", "unknown", "SessionStart", "UserPromptSubmit"}

func (d HookDiagnostic) valid() bool {
	if d.Host != "codex" && d.Host != "claude" && d.Host != "codex-mcp" {
		return false
	}
	if d.Event == "connection" {
		return d.Host == "codex-mcp" && d.Result == "connected"
	}
	if d.Event == "invocation" {
		return d.Result == "started"
	}
	if d.Event != "unknown" && d.Event != "SessionStart" && d.Event != "UserPromptSubmit" {
		return false
	}
	switch d.Result {
	case "invalid_payload", "unsupported_event", "token_unavailable", "connection_failed", "service_rejected", "service_error", "invalid_response", "delivered":
		return true
	}
	return false
}

// One atomically replaced file per host/event keeps disk usage bounded even
// when the daemon is offline. Separate invocation and outcome slots make an
// adapter killed before completion distinguishable from a completed attempt.
func RecordHookDiagnostic(home, host, event, result string) error {
	d := HookDiagnostic{host, event, result, time.Now().UTC()}
	if !d.valid() {
		return errors.New("invalid diagnostic labels")
	}
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return Atomic(diagnosticPath(home, host, event), b, 0600)
}

func diagnosticPath(home, host, event string) string {
	return filepath.Join(home, "hook-diagnostics", host+"-"+event+".json")
}

func ReadHookDiagnostics(home string) ([]HookDiagnostic, error) {
	out := []HookDiagnostic{}
	for _, h := range diagnosticHosts {
		for _, e := range diagnosticEvents {
			b, err := os.ReadFile(diagnosticPath(home, h, e))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, errors.New("hook diagnostics unavailable")
			}
			var d HookDiagnostic
			if json.Unmarshal(b, &d) != nil || !d.valid() || d.Host != h || d.Event != e || d.At.IsZero() {
				return nil, errors.New("invalid hook diagnostics")
			}
			out = append(out, d)
		}
	}
	return out, nil
}
