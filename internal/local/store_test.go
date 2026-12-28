package local

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemory(t *testing.T) {
	home := t.TempDir()
	s, e := Open(home)
	if e != nil {
		t.Fatal(e)
	}
	if v := s.View(); v.Persona != "default" || len(v.Styles) != 1 || v.Styles["default"] != "none" {
		t.Fatal(v)
	}
	slot := strings.Repeat("a", 64)
	ev := Event{Host: "codex", Kind: "UserPromptSubmit", Slot: slot, Relevant: true}
	c, e := s.Handle(ev)
	if e != nil || c != "" {
		t.Fatal(c, e)
	}
	if e = s.SetStyle("default", "kebab-case"); e != nil {
		t.Fatal(e)
	}
	c, e = s.Handle(ev)
	if e != nil || !strings.Contains(c, "kebab-case") {
		t.Fatal(c, e)
	}
	ev.Override = true
	c, e = s.Handle(ev)
	if e != nil || c != "" {
		t.Fatal(c, e)
	}
	ev.Override = false
	c, e = s.Handle(ev)
	if e != nil || !strings.Contains(c, "kebab-case") {
		t.Fatal(c, e)
	}
	c, e = s.Handle(Event{Host: "codex", Kind: "SessionStart", Source: "compact", Slot: slot})
	if e != nil || !strings.Contains(c, "kebab-case") {
		t.Fatal(c, e)
	}
	if e = s.CreatePersona("work"); e != nil {
		t.Fatal(e)
	}
	if e = s.SetPersona("work"); e != nil {
		t.Fatal(e)
	}
	c, e = s.Handle(Event{Host: "codex", Kind: "SessionStart", Source: "compact", Slot: slot})
	if e != nil || c != "" {
		t.Fatal(c, e)
	}
	if e = s.SetStyle("work", "snake_case"); e != nil {
		t.Fatal(e)
	}
	c, e = s.Handle(ev)
	if e != nil || !strings.Contains(c, "snake_case") {
		t.Fatal(c, e)
	}
	if e = s.RenamePersona("work", "review"); e != nil {
		t.Fatal(e)
	}
	if e = s.CreatePersona("review"); e == nil {
		t.Fatal("duplicate accepted")
	}
	if e = s.SetStyle("unknown", "none"); e == nil {
		t.Fatal("unknown accepted")
	}
	s, e = Open(home)
	if e != nil {
		t.Fatal(e)
	}
	v := s.View()
	if v.Persona != "review" || v.Styles["review"] != "snake_case" || v.Counts["review"] != 1 || v.Counts["default"] != 4 {
		t.Fatal(v)
	}
	if e = s.DeletePersona("review"); e != nil {
		t.Fatal(e)
	}
	v = s.View()
	if v.Persona != "default" || len(v.Styles) != 1 {
		t.Fatal(v)
	}
	for _, h := range v.Hits {
		if h.Persona == "review" {
			t.Fatal("deleted history retained")
		}
	}
	if e = s.DeletePersona("default"); e == nil {
		t.Fatal("last persona deleted")
	}
	if e = s.RenamePersona("default", "personal"); e != nil {
		t.Fatal(e)
	}
	s, e = Open(home)
	if e != nil || len(s.View().Styles) != 1 || s.View().Persona != "personal" {
		t.Fatal(e, s.View())
	}
	if e = s.CreatePersona("../invalid"); e == nil {
		t.Fatal("unsafe name accepted")
	}
}
func TestLegacyState(t *testing.T) {
	home := t.TempDir()
	old := State{Version: 1, Persona: "reviewer", Styles: map[string]string{"builder": "kebab-case", "reviewer": "snake_case"}, Counts: map[string]int{"reviewer": 5}, Hits: []Hit{}, Active: map[string]int64{}}
	b, _ := json.Marshal(old)
	if e := os.WriteFile(filepath.Join(home, "state.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(home)
	if e != nil {
		t.Fatal(e)
	}
	v := s.View()
	if v.Version != 2 || len(v.Styles) != 2 || v.Persona != "reviewer" || v.Styles["builder"] != "kebab-case" || v.Counts["reviewer"] != 5 {
		t.Fatal(v)
	}
	if e = s.RenamePersona("reviewer", "work"); e != nil {
		t.Fatal(e)
	}
	s, e = Open(home)
	if e != nil || s.View().Persona != "work" {
		t.Fatal(e)
	}
}
func TestHTTP(t *testing.T) {
	s, _ := Open(t.TempDir())
	h := Handler(s, "secret", Address)
	for _, tc := range []struct {
		method, path, host, origin, auth, body string
		status                                 int
	}{
		{"GET", "/", "evil.com", "", "", "", 403}, {"GET", "/", Address, "", "", "", 200},
		{"POST", "/style", Address, "http://evil.com", "", "{}", 403}, {"POST", "/hook", Address, "http://" + Address, "", "{}", 403},
		{"POST", "/style", Address, "http://" + Address, "", `{"persona":"default","style":"snake_case"}`, 204},
		{"POST", "/style", Address, "http://" + Address, "", `{"persona":"unknown","style":"snake_case"}`, 400},
		{"POST", "/persona/create", Address, "http://" + Address, "", `{"persona":"work"}`, 204},
		{"POST", "/persona/create", Address, "http://" + Address, "", `{"persona":"work"}`, 409},
		{"POST", "/persona", Address, "http://" + Address, "", `{"persona":"work"}`, 204},
		{"POST", "/persona/rename", Address, "http://" + Address, "", `{"persona":"work","name":"other"}`, 204},
		{"POST", "/persona/delete", Address, "http://" + Address, "", `{"persona":"other"}`, 204},
		{"POST", "/persona/delete", Address, "http://" + Address, "", `{"persona":"default"}`, 409},
		{"POST", "/control/stop", Address, "http://" + Address, "", "{}", 403},
		{"POST", "/control/status", Address, "", "Bearer secret", "{}", 200},
		{"POST", "/hook", Address, "", "Bearer secret", `{"host":"codex","kind":"UserPromptSubmit","relevant":true}`, 200},
		{"POST", "/hook", Address, "", "Bearer secret", `{"host":"codex","kind":"UserPromptSubmit","prompt":"secret"}`, 400},
	} {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", tc.auth)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%+v got %d: %s", tc, w.Code, w.Body.String())
		}
	}
}
