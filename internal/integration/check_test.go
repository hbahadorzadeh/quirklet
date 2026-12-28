package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hooks.json")
	exe := "/home/test user/bin/quirklet"
	c, e := Check(p, exe, "codex")
	if e != nil || len(c) != 2 || c[0].Problem == "" {
		t.Fatal(c, e)
	}
	if _, e = Edit(p, exe, "codex", true); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(p)
	c, e = Check(p, exe, "codex")
	if e != nil || len(c) != 2 || c[0].Problem != "" || c[1].Problem != "" {
		t.Fatal(c, e)
	}
	after, _ := os.ReadFile(p)
	if string(b) != string(after) {
		t.Fatal("Check modified config")
	}
	c, e = Check(p, "/different/quirklet", "codex")
	if e != nil || !strings.Contains(c[0].Problem, "differs") {
		t.Fatal(c, e)
	}
	if e = os.WriteFile(p, []byte(`{"hooks":[]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Check(p, exe, "codex"); e == nil {
		t.Fatal("malformed hooks accepted")
	}
}
