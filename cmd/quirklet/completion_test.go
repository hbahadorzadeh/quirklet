package main

import (
	"github.com/quirklet/quirklet/internal/local"
	"reflect"
	"testing"
)

func TestCompletion(t *testing.T) {
	home := t.TempDir()
	s, err := local.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CreatePersona("work-team"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, want []string }{
		{[]string{"sta"}, []string{"status"}},
		{[]string{"serve", "--f"}, []string{"--foreground"}},
		{[]string{"install", ""}, []string{"claude", "codex"}},
		{[]string{"hooks", "status", ""}, []string{"both", "claude", "codex"}},
		{[]string{"persona", "use", "w"}, []string{"work-team"}},
		{[]string{"persona", "rename", "work-team", ""}, nil},
		{[]string{"preference", "default", "s"}, []string{"snake_case"}},
		{[]string{"completion", "z"}, []string{"zsh"}},
	} {
		if got := completions(home, tc.args); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: got %v want %v", tc.args, got, tc.want)
		}
	}
}
