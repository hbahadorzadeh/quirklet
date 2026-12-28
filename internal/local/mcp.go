package local

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

const mcpHost = "codex-mcp"
const mcpVersion = "2025-11-25"

func supportedMCPVersion(v string) bool {
	return v == "2025-03-26" || v == "2025-06-18" || v == mcpVersion
}

// A small stateless, JSON-only Streamable HTTP endpoint. Authentication is
// independent of the control API. /mcp exposes only the two lifecycle hook
// tools; /mcp/memory exposes only the preference tools an agent may call.
func (s *Store) mcp(w http.ResponseWriter, r *http.Request, addr string, memory bool) {
	home := filepath.Dir(s.path)
	token, err := os.ReadFile(filepath.Join(home, "mcp-token"))
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+addr {
		http.Error(w, "invalid origin", 403)
		return
	}
	if err != nil || len(token) != 64 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), append([]byte("Bearer "), token...)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", 401)
		return
	}
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not supported", 405)
		return
	}
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !supportedMCPVersion(v) {
		http.Error(w, "unsupported protocol version", 400)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		http.Error(w, "invalid content type", 415)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	var req rpcRequest
	d := json.NewDecoder(r.Body)
	if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.JSONRPC != "2.0" || req.Method == "" {
		http.Error(w, "invalid JSON-RPC request", 400)
		return
	}
	if len(req.ID) == 0 {
		// Notifications cannot mutate memory.
		w.WriteHeader(202)
		return
	}
	if req.ID[0] != '"' && (req.ID[0] < '0' || req.ID[0] > '9') && req.ID[0] != '-' {
		http.Error(w, "invalid request id", 400)
		return
	}
	response := func(result any, code int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		out := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		if code != 0 {
			out["error"] = map[string]any{"code": code, "message": msg}
		} else {
			out["result"] = result
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	record := func(event, result string) { _ = RecordHookDiagnostic(home, mcpHost, event, result) }
	switch req.Method {
	case "initialize":
		var p struct {
			Version string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			response(nil, -32602, "Invalid params")
			return
		}
		v := p.Version
		if !supportedMCPVersion(v) {
			v = mcpVersion
		}
		name := "quirklet-hooks"
		if memory {
			name = "quirklet-memory"
		}
		if !memory {
			record("connection", "connected")
		}
		response(map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": name, "version": "0.10.0-dev"}}, 0, "")
	case "ping":
		response(map[string]any{}, 0, "")
	case "tools/list":
		if memory {
			response(map[string]any{"tools": memoryTools()}, 0, "")
			return
		}
		props := func(names ...string) map[string]any {
			m := map[string]any{}
			for _, n := range names {
				m[n] = map[string]string{"type": "string"}
			}
			return m
		}
		tool := func(name, desc string, p map[string]any, required []string) map[string]any {
			return map[string]any{"name": name, "description": desc, "inputSchema": map[string]any{"type": "object", "properties": p, "required": required, "additionalProperties": false}}
		}
		response(map[string]any{"tools": []any{
			tool("session_start", "Quirklet lifecycle hook for session start.", props("session_id", "source", "cwd"), []string{"session_id", "source"}),
			tool("user_prompt_submit", "Quirklet lifecycle hook for submitted prompts; records derived local signals only.", props("session_id", "prompt", "cwd"), []string{"session_id", "prompt"}),
		}}, 0, "")
	case "tools/call":
		if memory {
			result, code, msg := s.callMemoryTool(req.Params)
			response(result, code, msg)
			return
		}
		record("invocation", "started")
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			record("unknown", "invalid_payload")
			response(nil, -32602, "Invalid params")
			return
		}
		var a struct {
			Session *string `json:"session_id"`
			Source  *string `json:"source"`
			Prompt  *string `json:"prompt"`
			Cwd     string  `json:"cwd"`
		}
		dec := json.NewDecoder(bytes.NewReader(p.Arguments))
		dec.DisallowUnknownFields()
		event := "unknown"
		switch p.Name {
		case "session_start":
			event = "SessionStart"
		case "user_prompt_submit":
			event = "UserPromptSubmit"
		default:
			record(event, "unsupported_event")
			response(nil, -32602, "Unknown tool")
			return
		}
		if dec.Decode(&a) != nil || a.Session == nil || *a.Session == "" || (event == "SessionStart" && (a.Source == nil || a.Prompt != nil)) || (event == "UserPromptSubmit" && (a.Prompt == nil || a.Source != nil)) {
			record(event, "invalid_payload")
			response(nil, -32602, "Invalid arguments")
			return
		}
		source, prompt := "", ""
		if a.Source != nil {
			source = *a.Source
		}
		if a.Prompt != nil {
			prompt = *a.Prompt
		}
		ev := NormalizeHook("codex", event, source, *a.Session, prompt, a.Cwd)
		hint, err := s.Handle(ev)
		if err != nil {
			record(event, "service_error")
			response(nil, -32603, "Memory update failed")
			return
		}
		output := map[string]any{}
		if hint != "" {
			output["hookSpecificOutput"] = map[string]string{"hookEventName": event, "additionalContext": hint}
		}
		b, _ := json.Marshal(output)
		record(event, "delivered")
		response(map[string]any{"content": []any{map[string]string{"type": "text", "text": string(b)}}, "structuredContent": output}, 0, "")
	default:
		response(nil, -32601, "Method not found")
	}
}
