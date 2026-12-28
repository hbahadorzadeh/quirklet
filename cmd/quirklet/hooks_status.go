package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/quirklet/quirklet/internal/integration"
	"github.com/quirklet/quirklet/internal/local"
)

func hooksStatus(home, target string) error {
	hosts := []string{target}
	if target == "both" {
		hosts = []string{"codex", "claude"}
	}
	if target != "both" && target != "codex" && target != "claude" {
		return fmt.Errorf("expected codex, claude or both")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	service := "offline or not owned by this Quirklet home"
	if running(home) {
		service = "running"
	}
	fmt.Printf("Quirklet service: %s\n", service)
	s, stateErr := local.Open(home)
	var hits []local.Hit
	if stateErr == nil {
		hits = s.View().Hits
	}
	diagnostics, diagnosticErr := local.ReadHookDiagnostics(home)
	failed := false
	for _, host := range hosts {
		path, err := integration.Config(host)
		if err != nil {
			return err
		}
		fmt.Printf("\n%s: %s\n", host, path)
		checks, err := integration.Check(path, exe, host)
		if err != nil {
			fmt.Printf("  INVALID: %v\n", err)
			failed = true
		} else {
			for _, c := range checks {
				if c.Problem == "" {
					fmt.Printf("  OK      %s (%s)\n", c.Event, c.Transport)
				} else {
					fmt.Printf("  CHECK   %s: %s\n", c.Event, c.Problem)
					failed = true
				}
			}
		}
		for _, event := range []string{"SessionStart", "UserPromptSubmit"} {
			var last time.Time
			for _, h := range hits {
				if h.Host == host && h.Event == event && h.At.After(last) {
					last = h.At
				}
			}
			if !last.IsZero() {
				fmt.Printf("  Last observed %s: %s\n", event, last.Local().Format(time.RFC3339))
			} else if stateErr != nil {
				fmt.Printf("  Last observed %s: activity unavailable\n", event)
			} else {
				fmt.Printf("  Last observed %s: not in recent activity\n", event)
			}
		}
		if diagnosticErr != nil {
			fmt.Println("  Adapter diagnostics unavailable")
		} else {
			found := false
			for _, d := range diagnostics {
				if d.Host != host && !(host == "codex" && d.Host == "codex-mcp") {
					continue
				}
				found = true
				fmt.Printf("  %s %-16s %s (%s)\n", map[bool]string{true: "MCP", false: "Adapter"}[d.Host == "codex-mcp"], d.Event+":", d.Result, d.At.Local().Format(time.RFC3339))
			}
			if !found {
				fmt.Println("  Adapter: no invocation recorded by this version (or diagnostics not writable)")
			}
		}
	}
	fmt.Println("\nConfiguration checks do not prove host approval or execution. Restart the agent, submit a prompt, then check recent activity in quirklet dashboard or rerun this command.")
	if failed {
		return fmt.Errorf("one or more hook checks failed; use quirklet install <agent> to repair")
	}
	return nil
}
