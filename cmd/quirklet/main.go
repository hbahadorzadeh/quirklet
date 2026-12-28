package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/quirklet/quirklet/internal/integration"
	"github.com/quirklet/quirklet/internal/local"
)

var version = "dev"
var addr = local.Address
var client = &http.Client{Timeout: 750 * time.Millisecond, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type deliveryError struct {
	result string
	err    error
}

func (e *deliveryError) Error() string { return e.err.Error() }
func (e *deliveryError) Unwrap() error { return e.err }

func post(home, path string, v any) ([]byte, error) {
	token, e := os.ReadFile(filepath.Join(home, "token"))
	if e != nil {
		return nil, &deliveryError{"token_unavailable", e}
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequest("POST", "http://"+addr+path, bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+string(token))
	r, e := client.Do(req)
	if e != nil {
		return nil, &deliveryError{"connection_failed", e}
	}
	defer r.Body.Close()
	if r.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(r.Body, 512))
		result := "service_rejected"
		if r.StatusCode >= 500 {
			result = "service_error"
		}
		return nil, &deliveryError{result, fmt.Errorf("service status %d: %s", r.StatusCode, strings.TrimSpace(string(msg)))}
	}
	return io.ReadAll(io.LimitReader(r.Body, 8192))
}
func hook(home, host string) {
	fmt.Println(runHook(home, host, os.Stdin, post))
}

func runHook(home, host string, input io.Reader, send func(string, string, any) ([]byte, error)) string {
	if host != "codex" && host != "claude" {
		return "{}"
	}
	record := func(event, result string) {
		if local.RecordHookDiagnostic(home, host, event, result) != nil {
			fmt.Fprintln(os.Stderr, "Quirklet: unable to write local hook diagnostics")
		}
	}
	record("invocation", "started")
	event, result := "unknown", "invalid_payload"
	defer func() { record(event, result) }()

	// Only derived categorical signals and a session digest leave the one-shot adapter.
	var in struct {
		Kind    string `json:"hook_event_name"`
		Source  string `json:"source"`
		Session string `json:"session_id"`
		Prompt  string `json:"prompt"`
		Cwd     string `json:"cwd"`
	}
	decoder := json.NewDecoder(io.LimitReader(input, 4<<20))
	if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF {
		return "{}"
	}
	if in.Kind != "SessionStart" && in.Kind != "UserPromptSubmit" {
		result = "unsupported_event"
		return "{}"
	}
	event = in.Kind
	ev := local.NormalizeHook(host, in.Kind, in.Source, in.Session, in.Prompt, in.Cwd)
	if !ev.Valid() {
		return "{}"
	}
	b, e := send(home, "/hook", ev)
	if e != nil {
		result = "connection_failed"
		var failure *deliveryError
		if errors.As(e, &failure) {
			result = failure.result
		}
		return "{}"
	}
	var response map[string]any
	if json.Unmarshal(b, &response) != nil || response == nil {
		result = "invalid_response"
		return "{}"
	}
	result = "delivered"
	return string(b)
}
func usage() {
	fmt.Println(`Quirklet — local-first memory pilot

  quirklet serve                  Start the background service and dashboard
  quirklet serve --foreground     Run attached (development)
  quirklet stop | restart         Stop or restart the background service
  quirklet status                 Show service status
  quirklet dashboard              Print dashboard URL (contains a local access token)
  quirklet install codex|claude   Install user-level hooks
  quirklet install codex --mcp    Switch Codex to experimental HTTP MCP hooks
  quirklet hooks mcp-config      Print local MCP config with scoped credential
  quirklet uninstall codex|claude Remove only Quirklet hooks
  quirklet hooks status [codex|claude|both] Inspect managed hooks
  quirklet completion bash|zsh    Print shell completion script
  quirklet persona list
  quirklet persona create NAME
  quirklet persona use NAME
  quirklet persona rename OLD NEW
  quirklet persona delete NAME     Delete profile and its activity
  quirklet preference NAME none|kebab-case|snake_case|camelCase|PascalCase
  quirklet writer [status]         Show the learned memory matrix for the active persona
  quirklet writer on|shadow|off    Learn and suggest | learn only | disable learning
  quirklet writer reset            Forget the learned matrix of the active persona
  quirklet remember "TEXT" [--when WORD,PHRASE] [--here | --project DIR] [--for 3h|2d]
                                  Save a preference for the active persona
  quirklet prefs [list]            List preferences of the active persona
  quirklet prefs approve ID        Activate a preference proposed by an agent
  quirklet forget ID               Delete a preference
  quirklet mcp-config claude|codex Print setup for the agent memory tools
  quirklet version

State: ~/.quirklet (override with QUIRKLET_HOME)
Dashboard: http://127.0.0.1:8741/ (QUIRKLET_PORT can override port)`)
}
func run(a []string) error {
	if len(a) == 0 || a[0] == "help" || a[0] == "--help" {
		usage()
		return nil
	}
	if a[0] == "version" || a[0] == "--version" {
		fmt.Println(version)
		return nil
	}
	home, e := local.Home()
	if e != nil {
		return e
	}
	switch a[0] {
	case "__complete":
		for _, name := range completions(home, a[1:]) {
			fmt.Println(name)
		}
		return nil
	case "completion":
		if len(a) == 2 {
			return printCompletion(a[1])
		}
	case "hooks":
		if len(a) == 2 && a[1] == "mcp-config" {
			token, err := local.MCPToken(home)
			if err != nil {
				return err
			}
			fmt.Printf("[mcp_servers.%s]\nurl = %q\nhttp_headers = { Authorization = %q }\n", integration.MCPServer, "http://"+addr+"/mcp", "Bearer "+token)
			return nil
		}
		if len(a) >= 2 && len(a) <= 3 && a[1] == "status" {
			target := "both"
			if len(a) == 3 {
				target = a[2]
			}
			return hooksStatus(home, target)
		}

	case "serve":
		if len(a) == 1 {
			return startService(home)
		}
		if len(a) == 2 && a[1] == "--foreground" {
			return serveForeground(home)
		}
	case "stop":
		if len(a) == 1 {
			return stopService(home)
		}
	case "restart":
		if len(a) == 1 {
			if e = stopService(home); e != nil {
				return e
			}
			return startService(home)
		}
	case "dashboard":
		if len(a) != 1 {
			break
		}
		token, err := local.Token(home)
		if err != nil {
			return err
		}
		// The fragment is never sent to the server or written to its logs.
		fmt.Println("http://" + addr + "/#token=" + token)
		return nil
	case "remember":
		return remember(home, a[1:])
	case "prefs":
		if len(a) == 1 || (len(a) == 2 && a[1] == "list") {
			return listPrefs(home)
		}
		if len(a) == 3 && a[1] == "approve" {
			_, e = post(home, "/prefs/approve", map[string]string{"id": a[2]})
			return e
		}
	case "forget":
		if len(a) == 2 {
			_, e = post(home, "/prefs/delete", map[string]string{"id": a[1]})
			return e
		}
	case "writer":
		if len(a) == 1 || (len(a) == 2 && a[1] == "status") {
			return writerStatus(home)
		}
		if len(a) == 2 && (a[1] == "on" || a[1] == "shadow" || a[1] == "off") {
			_, e = post(home, "/writer/mode", map[string]string{"mode": a[1]})
			return e
		}
		if len(a) == 2 && a[1] == "reset" {
			_, e = post(home, "/writer/reset", struct{}{})
			return e
		}
	case "mcp-config":
		if len(a) == 2 {
			return printMemoryConfig(home, a[1])
		}
	case "status":
		if len(a) != 1 {
			break
		}
		if !running(home) {
			return errors.New("service offline or not owned by this Quirklet home; run quirklet serve")
		}
		fmt.Println("Quirklet is running at http://" + addr + "/")
		return nil
	case "hook":
		if len(a) == 2 {
			hook(home, a[1])
			return nil
		}
	case "install", "uninstall":
		mcp := len(a) == 3 && a[0] == "install" && a[1] == "codex" && a[2] == "--mcp"
		if len(a) != 2 && !mcp {
			break
		}
		config, e := integration.Config(a[1])
		if e != nil {
			return e
		}
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		exe, e = filepath.Abs(exe)
		if e != nil {
			return e
		}
		changed, e := integration.Edit(config, exe, a[1], a[0] == "install", mcp)
		if e != nil {
			return e
		}
		if changed {
			fmt.Println("Updated " + config + " (existing configuration backed up)")
		} else {
			fmt.Println("Already configured: " + config)
		}
		if a[0] == "install" {
			if mcp {
				fmt.Println("Add the output of quirklet hooks mcp-config to your Codex config.toml (contains a local secret). Both Codex CLI and desktop use this user-level configuration. Review and approve the changed hooks; local-only orchestration is required.")
			}
			fmt.Println("Start quirklet serve if not running; review and approve hooks in your agent, restart it, then submit a test prompt and run quirklet hooks status " + a[1] + ".")
		}
		return nil
	case "persona":
		if len(a) == 2 && a[1] == "list" {
			body, err := post(home, "/persona/list", struct{}{})
			if err != nil {
				return err
			}
			var list struct {
				Persona string            `json:"persona"`
				Styles  map[string]string `json:"styles"`
			}
			if err = json.Unmarshal(body, &list); err != nil {
				return err
			}
			names := make([]string, 0, len(list.Styles))
			for name := range list.Styles {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				marker := " "
				if name == list.Persona {
					marker = "*"
				}
				fmt.Printf("%s %s\t%s\n", marker, name, list.Styles[name])
			}
			return nil
		}
		if len(a) == 2 {
			_, e = post(home, "/persona", map[string]string{"persona": a[1]})
			return e
		}
		if len(a) == 3 {
			path := ""
			switch a[1] {
			case "create":
				path = "/persona/create"
			case "use":
				path = "/persona"
			case "delete":
				path = "/persona/delete"
			}
			if path != "" {
				_, e = post(home, path, map[string]string{"persona": a[2]})
				return e
			}
		}
		if len(a) == 4 && a[1] == "rename" {
			_, e = post(home, "/persona/rename", map[string]string{"persona": a[2], "name": a[3]})
			return e
		}
	case "preference":
		if len(a) != 3 {
			break
		}
		_, e = post(home, "/style", map[string]string{"persona": a[1], "style": a[2]})
		return e
	}
	usage()
	return errors.New("invalid command")
}
func main() {
	if p := os.Getenv("QUIRKLET_PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1024 || n > 65535 {
			fmt.Fprintln(os.Stderr, "invalid QUIRKLET_PORT")
			os.Exit(1)
		}
		addr = "127.0.0.1:" + strconv.Itoa(n)
	}
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
