package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/quirklet/quirklet/internal/local"
)

func TestHookDiagnostics(t *testing.T) {
	const payload = `{"hook_event_name":"UserPromptSubmit","prompt":"PRIVATE_SENTINEL","session_id":"SECRET_ID"}`
	cases := []struct {
		name, input, event, want, body string
		err                            error
	}{
		{"malformed", "{", "unknown", "invalid_payload", "", nil},
		{"trailing", payload + "{}", "unknown", "invalid_payload", "", nil},
		{"unknown", `{"hook_event_name":"SECRET_EVENT"}`, "unknown", "unsupported_event", "", nil},
		{"token", payload, "UserPromptSubmit", "token_unavailable", "", &deliveryError{"token_unavailable", errors.New("PRIVATE_SENTINEL")}},
		{"offline", payload, "UserPromptSubmit", "connection_failed", "", errors.New("PRIVATE_SENTINEL")},
		{"rejected", payload, "UserPromptSubmit", "service_rejected", "", &deliveryError{"service_rejected", errors.New("PRIVATE_SENTINEL")}},
		{"server error", payload, "UserPromptSubmit", "service_error", "", &deliveryError{"service_error", errors.New("PRIVATE_SENTINEL")}},
		{"response", payload, "UserPromptSubmit", "invalid_response", "not JSON", nil},
		{"delivered", payload, "UserPromptSubmit", "delivered", `{"hookSpecificOutput":{}}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			called := false
			response := runHook(home, "codex", strings.NewReader(c.input), func(_, path string, v any) ([]byte, error) {
				called = true
				if path != "/hook" || !v.(local.Event).Valid() {
					t.Fatal("invalid outgoing event")
				}
				diagnostics, err := local.ReadHookDiagnostics(home)
				if err != nil || len(diagnostics) != 1 || diagnostics[0].Result != "started" {
					t.Fatalf("missing pre-delivery record: %v %v", diagnostics, err)
				}
				return []byte(c.body), c.err
			})
			if called != (c.event != "unknown") {
				t.Fatal("unexpected service call")
			}
			if c.want != "delivered" && response != "{}" {
				t.Fatalf("not fail-open: %s", response)
			}
			rows, err := local.ReadHookDiagnostics(home)
			if err != nil || len(rows) != 2 || rows[1].Event != c.event || rows[1].Result != c.want {
				t.Fatalf("unexpected diagnostics: %v %v", rows, err)
			}
		})
	}
}
