package integration

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Check verifies the exact managed entries installed by Edit. It only reads the
// configuration; it neither executes a configured command nor rewrites the file.
type HookCheck struct {
	Event     string
	Problem   string
	Transport string
}

func Check(path, exe, host string) ([]HookCheck, error) {
	if host != "codex" && host != "claude" {
		return nil, fmt.Errorf("invalid host")
	}
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return []HookCheck{{Event: events[0], Problem: "configuration file missing"}, {Event: events[1], Problem: "configuration file missing"}}, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 16<<20 {
		return nil, fmt.Errorf("configuration is not a regular file or is too large")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, 16<<20))
	decoder.UseNumber()
	var root map[string]any
	if err = decoder.Decode(&root); err != nil || root == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("invalid configuration JSON")
	}
	hooks := map[string]any{}
	if x, ok := root["hooks"]; ok {
		hooks, ok = x.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid hooks object")
		}
	}
	var result []HookCheck
	for _, event := range events {
		check := HookCheck{Event: event}
		count := 0
		valid := 0
		if x, present := hooks[event]; present {
			groups, ok := x.([]any)
			if !ok {
				return nil, fmt.Errorf("invalid %s hook groups", event)
			}
			for _, x := range groups {
				group, ok := x.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("invalid %s hook group", event)
				}
				handlers, ok := group["hooks"].([]any)
				if !ok {
					return nil, fmt.Errorf("invalid %s hook handlers", event)
				}
				for _, y := range handlers {
					h, ok := y.(map[string]any)
					if !ok {
						return nil, fmt.Errorf("invalid %s hook handler", event)
					}
					cmd, _ := h["command"].(string)
					if !strings.HasSuffix(cmd, " hook "+host+marker) && !(host == "codex" && (isMCP(h) || unmarked(h, exe, host))) {
						continue
					}
					count++
					matcher, hasMatcher := group["matcher"]
					timeout, _ := h["timeout"].(json.Number)
					if (!hasMatcher || matcher == "" || matcher == "*") && timeout.String() == "3" {
						if (managed(h, host) && cmd == Command(exe, host)) || (host == "codex" && unmarked(h, exe, host)) {
							valid++
							check.Transport = "command"
						}
						if host == "codex" && isMCP(h) {
							want, _ := json.Marshal(mcpHandler(event))
							got, _ := json.Marshal(h)
							if string(want) == string(got) {
								valid++
								check.Transport = "mcp"
							}
						}
					}
				}
			}
		}
		switch {
		case count == 0:
			check.Problem = "managed hook missing"
		case count > 1:
			check.Problem = "duplicate managed hooks"
		case valid != 1:
			check.Problem = "managed hook differs from installed command, scope or timeout"
		}
		if host == "claude" && root["disableAllHooks"] == true {
			check.Problem = "hooks disabled in user configuration"
		}
		result = append(result, check)
	}
	return result, nil
}
