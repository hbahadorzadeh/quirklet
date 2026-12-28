package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quirklet/quirklet/internal/writer"
)

func loadModel(t *testing.T, name string) *writer.Model {
	t.Helper()
	m, err := writer.LoadDir("../../release/models", name)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func prompt(t *testing.T, s *Store, session, text string) string {
	t.Helper()
	c, err := s.Handle(NormalizeHook("claude", "UserPromptSubmit", "", session, text, ""))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStyleExtraction(t *testing.T) {
	for text, want := range map[string]string{
		"cache key in camelCase":            "camelCase",
		"cache keys, snake case please":     "snake_case",
		"SCREAMING_SNAKE_CASE cache key":    "snake_case",
		"camelCase or kebab-case cache key": "",
		"name the cache key":                "",
	} {
		if got := NormalizeHook("codex", "UserPromptSubmit", "", "", text, "").Style; got != want {
			t.Errorf("%q: got %q want %q", text, got, want)
		}
	}
}

func TestLearnedMemory(t *testing.T) {
	home := t.TempDir()
	s, _ := Open(home)
	primary := loadModel(t, "writer-primary")
	if err := s.SetModel(primary); err != nil {
		t.Fatal(err)
	}
	// Nothing learned, nothing configured: silent.
	if c := prompt(t, s, "a", "name the cache key"); c != "" {
		t.Fatal(c)
	}
	// Repeated explicit choices build the matrix; one choice is not enough.
	prompt(t, s, "a", "cache key in camelCase")
	if c := prompt(t, s, "a", "name the cache key"); strings.Contains(c, "camelCase") {
		t.Fatal("suggested after a single choice")
	}
	for i := 0; i < 4; i++ {
		prompt(t, s, "a", "make the cache key camelCase")
	}
	st, _ := s.WriterStatus("")
	if st.Preferred != "camelCase" || st.Margin < confidentMargin || st.Events != 5 || st.Model != "writer-primary" {
		t.Fatalf("%+v", st)
	}
	c := prompt(t, s, "b", "name the cache key")
	if !strings.Contains(c, "camelCase") || !strings.Contains(c, "learned by Quirklet; tentative") {
		t.Fatal(c)
	}
	// Overriding the suggestion counts against it and for the chosen style.
	prompt(t, s, "b", "cache key, snake_case this time")
	f := s.View().Writer["default"]
	last := f.Events[len(f.Events)-2:]
	if last[0].Kind != "observe" || last[0].Option != 2 || last[0].Reward != rewardRejected || last[1].Option != 1 || last[1].Reward != rewardChosen {
		t.Fatalf("%+v", last)
	}
	// A new task clears temporary memory, once.
	for i := 0; i < 2; i++ {
		if _, err := s.Handle(NormalizeHook("claude", "SessionStart", "startup", "c", "", "")); err != nil {
			t.Fatal(err)
		}
	}
	f = s.View().Writer["default"]
	if f.Events[len(f.Events)-1].Kind != "reset" || f.Events[len(f.Events)-2].Kind == "reset" {
		t.Fatal("reset not recorded exactly once")
	}
	if f.Memory.W != ([writer.Options][writer.Work]float64{}) {
		t.Fatal("working memory survived the task boundary")
	}
	// The explicit default always wins and is a lasting declaration.
	if err := s.SetStyle("default", "kebab-case"); err != nil {
		t.Fatal(err)
	}
	if c := prompt(t, s, "d", "name the cache key"); !strings.Contains(c, "use kebab-case") || strings.Contains(c, "learned") {
		t.Fatal(c)
	}
	f = s.View().Writer["default"]
	if e := f.Events[len(f.Events)-1]; e.Kind != "declare" || e.Option != 0 || e.Scope != 1 {
		t.Fatalf("%+v", e)
	}

	// Durable and reproducible: reopening and replaying gives the same matrix.
	saved := s.View().Writer["default"]
	s2, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if err = s2.SetModel(primary); err != nil {
		t.Fatal(err)
	}
	replayed := FamilyMemory{Events: saved.Events}
	if err = replayed.rebuild(primary); err != nil {
		t.Fatal(err)
	}
	if s2.View().Writer["default"].Memory != saved.Memory || replayed.Memory != saved.Memory {
		t.Fatal("matrix is not the replay of its events")
	}
	// A different model re-derives the matrix from the same events.
	alt := loadModel(t, "writer-alternate")
	if err = s2.SetModel(alt); err != nil {
		t.Fatal(err)
	}
	if f := s2.View().Writer["default"]; f.Model != alt.SHA256 || len(f.Events) != len(saved.Events) || f.Memory == saved.Memory {
		t.Fatal("model swap did not rebuild")
	}
	b, _ := os.ReadFile(filepath.Join(home, "state.json"))
	if strings.Contains(string(b), "this time") || strings.Contains(string(b), "make the") {
		t.Fatal("prompt text persisted")
	}
}

func TestWriterModesAndFailOpen(t *testing.T) {
	s, _ := Open(t.TempDir())
	// No model: events are still recorded, no learned hint, no error.
	for i := 0; i < 6; i++ {
		prompt(t, s, "a", "cache key in PascalCase")
	}
	if c := prompt(t, s, "a", "cache key"); c != "" {
		t.Fatal(c)
	}
	if st, _ := s.WriterStatus(""); st.Events != 6 || st.Model != "" {
		t.Fatalf("%+v", st)
	}
	// Loading a model later replays the history.
	if err := s.SetModel(loadModel(t, "writer-primary")); err != nil {
		t.Fatal(err)
	}
	if c := prompt(t, s, "a", "cache key"); !strings.Contains(c, "PascalCase") {
		t.Fatal(c)
	}
	// Shadow: keeps learning, never suggests.
	if err := s.SetWriterMode(WriterShadow); err != nil {
		t.Fatal(err)
	}
	prompt(t, s, "a", "cache key in PascalCase")
	if c := prompt(t, s, "a", "cache key"); c != "" {
		t.Fatal("shadow mode delivered", c)
	}
	if st, _ := s.WriterStatus(""); st.Events != 7 {
		t.Fatal(st.Events)
	}
	// Off: no learning.
	_ = s.SetWriterMode(WriterOff)
	prompt(t, s, "a", "cache key in PascalCase")
	if st, _ := s.WriterStatus(""); st.Events != 7 {
		t.Fatal("off mode recorded")
	}
	if s.SetWriterMode("loud") == nil {
		t.Fatal("invalid mode accepted")
	}
	// Persona isolation, rename and reset.
	_ = s.SetWriterMode(WriterOn)
	_ = s.CreatePersona("work")
	_ = s.SetPersona("work")
	if c := prompt(t, s, "w", "cache key"); c != "" {
		t.Fatal("matrix leaked across personas")
	}
	_ = s.RenamePersona("default", "home")
	if st, _ := s.WriterStatus("home"); st.Events != 7 {
		t.Fatal("rename lost the matrix")
	}
	if err := s.ResetWriter("home"); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.WriterStatus("home"); st.Events != 0 || st.Margin != 0 {
		t.Fatal("reset kept the matrix")
	}
}
