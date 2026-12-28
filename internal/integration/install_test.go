package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallUninstall(t *testing.T) {
	for _, host := range []string{"codex", "claude"} {
		t.Run(host, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.json")
			orig := `{"preferences":{"keep":true},"hooks":{"UserPromptSubmit":[{"matcher":"x","hooks":[{"type":"command","command":"echo keep"}]}],"Stop":[{"hooks":[{"type":"command","command":"echo stop"}]}]}}`
			if e := os.WriteFile(p, []byte(orig), 0600); e != nil {
				t.Fatal(e)
			}
			exe := "/path with space/it's/quirklet"
			if c, e := Edit(p, exe, host, true); !c || e != nil {
				t.Fatal(c, e)
			}
			b, _ := os.ReadFile(p)
			if !strings.Contains(string(b), "echo keep") || !strings.Contains(string(b), "echo stop") || strings.Count(string(b), marker) != 2 {
				t.Fatal(string(b))
			}
			if c, e := Edit(p, exe, host, true); c || e != nil {
				t.Fatal(c, e)
			}
			if c, e := Edit(p, exe, host, false); !c || e != nil {
				t.Fatal(c, e)
			}
			b, _ = os.ReadFile(p)
			var got, want any
			json.Unmarshal(b, &got)
			json.Unmarshal([]byte(orig), &want)
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			if string(g) != string(w) {
				t.Fatal(string(g), string(w))
			}
			if c, e := Edit(p, exe, host, false); c || e != nil {
				t.Fatal(c, e)
			}
		})
	}
}
func TestMalformed(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte(`{"hooks":null}`), 0600)
	if _, e := Edit(p, "/x", "codex", true); e == nil {
		t.Fatal("overwrote invalid config")
	}
}

func TestMCPMigration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hooks.json")
	exe := "/path/quirklet"
	orig := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"/path/quirklet hook codex","timeout":3},{"type":"command","command":"echo keep"}]}]}}`
	if e := os.WriteFile(p, []byte(orig), 0600); e != nil {
		t.Fatal(e)
	}
	if changed, e := Edit(p, exe, "codex", true, true); !changed || e != nil {
		t.Fatal(changed, e)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "hook codex") || !strings.Contains(string(b), "echo keep") || strings.Count(string(b), "mcp_tool") != 2 {
		t.Fatal(string(b))
	}
	if checks, e := Check(p, exe, "codex"); e != nil || len(checks) != 2 || checks[0].Problem != "" || checks[1].Problem != "" || checks[0].Transport != "mcp" {
		t.Fatal(checks, e)
	}
	if changed, e := Edit(p, exe, "codex", true, true); changed || e != nil {
		t.Fatal(changed, e)
	}
	if changed, e := Edit(p, exe, "codex", true); !changed || e != nil {
		t.Fatal(changed, e)
	}
	b, _ = os.ReadFile(p)
	if strings.Contains(string(b), "mcp_tool") || strings.Count(string(b), marker) != 2 || !strings.Contains(string(b), "echo keep") {
		t.Fatal(string(b))
	}
}
