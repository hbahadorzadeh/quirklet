package local

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCP(t *testing.T) {
	home := t.TempDir()
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetStyle("default", "snake_case"); err != nil {
		t.Fatal(err)
	}
	h := Handler(s, "control-token", Address)
	token, err := MCPToken(home)
	if err != nil {
		t.Fatal(err)
	}
	req := func(method, path, secret, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+Address+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	if w := req("POST", "/mcp", "control-token", "", init); w.Code != 401 {
		t.Fatal("control credential accepted by MCP", w.Code)
	}
	if w := req("POST", "/mcp", token, "http://evil.example", init); w.Code != 403 {
		t.Fatal("foreign origin accepted", w.Code)
	}
	if w := req("POST", "/control/stop", token, "", "{}"); w.Code != 401 {
		t.Fatal("MCP credential accepted by control", w.Code)
	}
	if w := req("GET", "/mcp", token, "", ""); w.Code != 405 {
		t.Fatal("GET not rejected", w.Code)
	}
	if w := req("POST", "/mcp", token, "", init); w.Code != 200 || !strings.Contains(w.Body.String(), "2025-11-25") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := req("POST", "/mcp", token, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != 202 {
		t.Fatal(w.Code)
	}
	if w := req("POST", "/mcp", token, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "user_prompt_submit") {
		t.Fatal(w.Code, w.Body.String())
	}
	call := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"user_prompt_submit","arguments":{"session_id":"PRIVATE_SESSION","prompt":"cache key PRIVATE_PROMPT"}}}`
	if w := req("POST", "/mcp", "wrong", "", call); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if s.View().Counts["default"] != 0 {
		t.Fatal("unauthorized event recorded")
	}
	w := req("POST", "/mcp", token, "", call)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	var response struct {
		Result struct {
			Structured map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Result.Structured["hookSpecificOutput"] == nil || !strings.Contains(w.Body.String(), "snake_case") {
		t.Fatal(w.Body.String())
	}
	if s.View().Counts["default"] != 1 {
		t.Fatal("event not recorded exactly once")
	}
	session := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"session_start","arguments":{"session_id":"PRIVATE_SESSION","source":"startup"}}}`
	if w := req("POST", "/mcp", token, "", session); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if s.View().Counts["default"] != 1 {
		t.Fatal("session counted as prompt")
	}
	b, err := os.ReadFile(filepath.Join(home, "state.json"))
	if err != nil || strings.Contains(string(b), "PRIVATE_") {
		t.Fatal("raw payload persisted")
	}
	diagnostics, err := ReadHookDiagnostics(home)
	if err != nil || len(diagnostics) != 4 {
		t.Fatal(diagnostics, err)
	}
	for _, d := range diagnostics {
		if d.Host != "codex-mcp" {
			t.Fatal(d)
		}
	}
}
