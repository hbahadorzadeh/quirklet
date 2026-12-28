package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/quirklet/quirklet/internal/local"
)

const MCPServer = "quirklet_hooks"

const marker = " # quirklet-managed-v1"

var events = []string{"SessionStart", "UserPromptSubmit"}

func Config(host string) (string, error) {
	h, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	switch host {
	case "codex":
		p := os.Getenv("CODEX_HOME")
		if p == "" {
			p = filepath.Join(h, ".codex")
		}
		return filepath.Join(p, "hooks.json"), nil
	case "claude":
		p := os.Getenv("CLAUDE_CONFIG_DIR")
		if p == "" {
			p = filepath.Join(h, ".claude")
		}
		return filepath.Join(p, "settings.json"), nil
	}
	return "", errors.New("expected codex or claude")
}
func quote(s string) string           { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
func Command(exe, host string) string { return quote(exe) + " hook " + host + marker }
func managed(h map[string]any, host string) bool {
	cmd, _ := h["command"].(string)
	return h["type"] == "command" && strings.HasSuffix(cmd, " hook "+host+marker)
}

// Preserve all unrelated keys and handlers. Refuse malformed files rather than overwrite.
func Edit(path, exe, host string, install bool, useMCP ...bool) (bool, error) {
	if host != "codex" && host != "claude" {
		return false, errors.New("invalid host")
	}
	mcp := len(useMCP) > 0 && useMCP[0]
	if mcp && (host != "codex" || !install) {
		return false, errors.New("MCP is only supported for Codex installation")
	}
	root := map[string]any{}
	b, e := os.ReadFile(path)
	exists := e == nil
	if exists {
		decoder := json.NewDecoder(bytes.NewReader(b))
		decoder.UseNumber()
		if e = decoder.Decode(&root); e != nil || root == nil || decoder.Decode(new(any)) != io.EOF {
			return false, errors.New("invalid configuration JSON")
		}
	} else if !os.IsNotExist(e) {
		return false, e
	} else if !install {
		return false, nil
	}
	before, _ := json.Marshal(root)
	var hooks map[string]any
	if x, ok := root["hooks"]; ok {
		var ok bool
		hooks, ok = x.(map[string]any)
		if !ok {
			return false, errors.New("invalid hooks object")
		}
	} else {
		hooks = map[string]any{}
	}
	for _, event := range events {
		var groups []any
		if x, ok := hooks[event]; ok {
			var ok bool
			groups, ok = x.([]any)
			if !ok {
				return false, errors.New("invalid hook group")
			}
		}
		out := []any{}
		for _, x := range groups {
			group, ok := x.(map[string]any)
			if !ok {
				return false, errors.New("invalid hook group object")
			}
			hs, ok := group["hooks"].([]any)
			if !ok {
				return false, errors.New("invalid hook handlers")
			}
			keep := []any{}
			removed := false
			for _, y := range hs {
				h, ok := y.(map[string]any)
				if !ok {
					return false, errors.New("invalid hook handler")
				}
				if managed(h, host) || (host == "codex" && (isMCP(h) || unmarked(h, exe, host))) {
					removed = true
				} else {
					keep = append(keep, h)
				}
			}
			if !removed || len(keep) > 0 {
				if removed {
					group["hooks"] = keep
				}
				out = append(out, group)
			}
		}
		if install {
			handler := map[string]any{"type": "command", "command": Command(exe, host), "timeout": 3}
			if mcp {
				handler = mcpHandler(event)
			}
			out = append(out, map[string]any{"hooks": []any{handler}})
		}
		if len(out) == 0 {
			delete(hooks, event)
		} else {
			hooks[event] = out
		}
	}
	if len(hooks) > 0 {
		root["hooks"] = hooks
	} else {
		delete(root, "hooks")
	}
	after, _ := json.Marshal(root)
	if string(before) == string(after) {
		return false, nil
	}
	if exists {
		// Reject symlinks and concurrent edits; only touch the explicitly requested config.
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() {
			return false, errors.New("configuration must be a regular file")
		}
		now, e := os.ReadFile(path)
		if e != nil || string(now) != string(b) {
			return false, errors.New("configuration changed; retry")
		}
		backup := path + ".quirklet-backup-" + fmt.Sprint(time.Now().UnixNano())
		if e = local.Atomic(backup, b, 0600); e != nil {
			return false, e
		}
	}
	data, e := json.MarshalIndent(root, "", "  ")
	if e != nil {
		return false, e
	}
	return true, local.Atomic(path, append(data, '\n'), 0600)
}

func unmarked(h map[string]any, exe, host string) bool {
	return h["type"] == "command" && (h["command"] == quote(exe)+" hook "+host || h["command"] == exe+" hook "+host)
}
func isMCP(h map[string]any) bool {
	return h["type"] == "mcp_tool" && h["server"] == MCPServer && (h["tool"] == "session_start" || h["tool"] == "user_prompt_submit")
}
func mcpHandler(event string) map[string]any {
	tool := "session_start"
	input := map[string]any{"session_id": "${session_id}", "source": "${source}"}
	if event == "UserPromptSubmit" {
		tool = "user_prompt_submit"
		input = map[string]any{"session_id": "${session_id}", "prompt": "${prompt}"}
	}
	return map[string]any{"type": "mcp_tool", "server": MCPServer, "tool": tool, "input": input, "timeout": 3}
}
