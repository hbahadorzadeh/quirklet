package main

import (
	"testing"
	"time"
)

func TestParseRemember(t *testing.T) {
	in, err := parseRemember([]string{"Prefer", "pnpm", "--when", "install, package manager", "--here", "--for", "2d"}, func() (string, error) { return "/work/app", nil })
	if err != nil || in.Text != "Prefer pnpm" || len(in.Triggers) != 2 || in.Project != "/work/app" || in.ExpiresIn != int64(48*time.Hour/time.Second) {
		t.Fatalf("%+v %v", in, err)
	}
	for _, bad := range [][]string{{}, {"--when"}, {"x", "--for", "soon"}, {"x", "--for", "-3h"}, {"x", "--bogus"}} {
		if _, err := parseRemember(bad, nil); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
