package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/quirklet/quirklet/internal/local"
)

// parseFor accepts Go durations plus a day suffix, e.g. 90m, 3h, 2d.
func parseFor(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || n <= 0 {
			return 0, errors.New("invalid --for duration")
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, errors.New("invalid --for duration (examples: 90m, 3h, 2d)")
	}
	return d, nil
}

func parseRemember(args []string, getwd func() (string, error)) (local.PreferenceInput, error) {
	var in local.PreferenceInput
	var text []string
	for i := 0; i < len(args); i++ {
		value := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", args[i])
			}
			i++
			return args[i], nil
		}
		switch args[i] {
		case "--when":
			v, err := value()
			if err != nil {
				return in, err
			}
			for _, t := range strings.Split(v, ",") {
				if t = strings.TrimSpace(t); t != "" {
					in.Triggers = append(in.Triggers, t)
				}
			}
		case "--here":
			dir, err := getwd()
			if err != nil {
				return in, err
			}
			in.Project = dir
		case "--project":
			v, err := value()
			if err != nil {
				return in, err
			}
			if in.Project, err = filepath.Abs(v); err != nil {
				return in, err
			}
		case "--for":
			v, err := value()
			if err != nil {
				return in, err
			}
			d, err := parseFor(v)
			if err != nil {
				return in, err
			}
			in.ExpiresIn = int64(d / time.Second)
		default:
			if strings.HasPrefix(args[i], "--") {
				return in, fmt.Errorf("unknown option %s", args[i])
			}
			text = append(text, args[i])
		}
	}
	in.Text = strings.Join(text, " ")
	if strings.TrimSpace(in.Text) == "" {
		return in, errors.New(`usage: quirklet remember "TEXT" [--when WORD,PHRASE] [--here | --project DIR] [--for 3h|2d]`)
	}
	return in, nil
}

func remember(home string, args []string) error {
	in, err := parseRemember(args, os.Getwd)
	if err != nil {
		return err
	}
	body, err := post(home, "/prefs/add", struct {
		Source string `json:"source"`
		local.PreferenceInput
	}{"cli", in})
	if err != nil {
		return err
	}
	var p local.Preference
	if err = json.Unmarshal(body, &p); err != nil {
		return err
	}
	fmt.Println("Saved " + p.ID + ": " + p.Text)
	return nil
}

func listPrefs(home string) error {
	body, err := post(home, "/prefs/list", struct{}{})
	if err != nil {
		return err
	}
	var out struct {
		Persona string             `json:"persona"`
		Prefs   []local.Preference `json:"prefs"`
	}
	if err = json.Unmarshal(body, &out); err != nil {
		return err
	}
	fmt.Printf("Persona %s: %d preference(s)\n", out.Persona, len(out.Prefs))
	for _, p := range out.Prefs {
		scope := []string{}
		if p.Pending {
			scope = append(scope, "PENDING (agent proposal; approve with quirklet prefs approve "+p.ID+")")
		}
		if len(p.Triggers) > 0 {
			scope = append(scope, "when "+strings.Join(p.Triggers, ", "))
		} else {
			scope = append(scope, "every session")
		}
		if p.Project != "" {
			scope = append(scope, "in "+p.Project)
		}
		if p.Expires > 0 {
			scope = append(scope, "until "+time.Unix(p.Expires, 0).Local().Format("2006-01-02 15:04"))
		}
		fmt.Printf("  %s  %s\n          %s\n", p.ID, p.Text, strings.Join(scope, " · "))
	}
	return nil
}

func printMemoryConfig(home, host string) error {
	token, err := local.MCPToken(home)
	if err != nil {
		return err
	}
	url := "http://" + addr + "/mcp/memory"
	switch host {
	case "claude":
		fmt.Printf("claude mcp add --transport http --scope user quirklet %s --header %q\n", url, "Authorization: Bearer "+token)
	case "codex":
		fmt.Printf("[mcp_servers.quirklet_memory]\nurl = %q\nhttp_headers = { Authorization = %q }\n", url, "Bearer "+token)
	default:
		return errors.New("expected claude or codex")
	}
	fmt.Fprintln(os.Stderr, "The output contains a local secret. Agent-proposed preferences stay pending until you approve them.")
	return nil
}

func writerStatus(home string) error {
	body, err := post(home, "/writer/status", struct{}{})
	if err != nil {
		return err
	}
	var st local.WriterStatus
	if err = json.Unmarshal(body, &st); err != nil {
		return err
	}
	model := st.Model
	if model == "" {
		model = "unavailable (events are kept and replayed when a model loads)"
	}
	fmt.Printf("Learned memory · persona %s · mode %s · model %s\n", st.Persona, st.Mode, model)
	fmt.Printf("Family: cache-key naming · %d feedback events\n", st.Events)
	for i, o := range st.Options {
		fmt.Printf("  %-11s %7.3f\n", o, st.Scores[i])
	}
	switch {
	case st.Explicit != "none":
		fmt.Printf("Explicit default %s takes precedence over the learned ranking.\n", st.Explicit)
	case st.Preferred != "" && st.Margin >= st.Threshold:
		fmt.Printf("Suggesting %s (margin %.3f >= %.1f).\n", st.Preferred, st.Margin, st.Threshold)
	default:
		fmt.Printf("Not confident yet (margin %.3f < %.1f); no learned suggestion is sent.\n", st.Margin, st.Threshold)
	}
	return nil
}
