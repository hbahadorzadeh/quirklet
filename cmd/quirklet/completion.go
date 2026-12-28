package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/quirklet/quirklet/internal/local"
)

// Shell adapters pass completed words plus the current prefix to __complete.
// This keeps the command grammar and dynamic persona suggestions in one place.
const bashCompletion = `# Quirklet Bash completion
_quirklet_complete() {
    local item i
    local -a args
    COMPREPLY=()
    args=()
    for ((i=1; i<COMP_CWORD; i++)); do args+=("${COMP_WORDS[i]}"); done
    args+=("${COMP_WORDS[COMP_CWORD]-}")
    while IFS= read -r item; do
        [[ -n "$item" ]] && COMPREPLY+=("$item")
    done < <(command quirklet __complete "${args[@]}" 2>/dev/null)
    return 0
}
complete -F _quirklet_complete quirklet
`
const zshCompletion = `# Quirklet Zsh completion
_quirklet() {
    local -a args candidates
    local i
    for ((i=2; i<CURRENT; i++)); do args+=("${words[i]}"); done
    args+=("$PREFIX")
    candidates=("${(@f)$(command quirklet __complete "${args[@]}" 2>/dev/null)}")
    (( ${#candidates} )) && compadd -a candidates
}
if (( ! $+functions[compdef] )); then
    autoload -Uz compinit
    compinit
fi
if (( $+functions[compdef] )); then
    compdef _quirklet quirklet
fi
`

func completions(home string, args []string) []string {
	if len(args) == 0 {
		args = []string{""}
	}
	before, prefix := args[:len(args)-1], args[len(args)-1]
	var candidates []string
	personas := func() []string {
		s, err := local.Open(home)
		if err != nil {
			return nil
		}
		var names []string
		for name := range s.View().Styles {
			names = append(names, name)
		}
		return names
	}
	if len(before) == 0 {
		candidates = []string{"serve", "stop", "restart", "status", "dashboard", "install", "uninstall", "hooks", "persona", "preference", "remember", "prefs", "writer", "forget", "mcp-config", "completion", "version", "help", "--help", "--version"}
	} else {
		switch before[0] {
		case "serve":
			if len(before) == 1 {
				candidates = []string{"--foreground"}
			}
		case "install", "uninstall":
			if len(before) == 2 && before[0] == "install" && before[1] == "codex" {
				candidates = []string{"--mcp"}
			}
			if len(before) == 1 {
				candidates = []string{"codex", "claude"}
			}
		case "completion":
			if len(before) == 1 {
				candidates = []string{"bash", "zsh"}
			}
		case "hooks":
			if len(before) == 1 {
				candidates = []string{"status", "mcp-config"}
			} else if len(before) == 2 && before[1] == "status" {
				candidates = []string{"codex", "claude", "both"}
			}
		case "persona":
			if len(before) == 1 {
				candidates = []string{"list", "create", "use", "rename", "delete"}
				candidates = append(candidates, personas()...)
			} else if len(before) == 2 && (before[1] == "use" || before[1] == "rename" || before[1] == "delete") {
				candidates = personas()
			}
		case "writer":
			if len(before) == 1 {
				candidates = []string{"status", "on", "shadow", "off", "reset"}
			}
		case "mcp-config":
			if len(before) == 1 {
				candidates = []string{"claude", "codex"}
			}
		case "prefs":
			if len(before) == 1 {
				candidates = []string{"list", "approve"}
			}
		case "remember":
			if len(before) >= 2 {
				candidates = []string{"--when", "--here", "--project", "--for"}
			}
		case "preference":
			if len(before) == 1 {
				candidates = personas()
			} else if len(before) == 2 {
				candidates = []string{"none", "kebab-case", "snake_case", "camelCase", "PascalCase"}
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, v := range candidates {
		if strings.HasPrefix(v, prefix) && !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	sort.Strings(out)
	return out
}
func printCompletion(shell string) error {
	switch shell {
	case "bash":
		fmt.Print(bashCompletion)
	case "zsh":
		fmt.Print(zshCompletion)
	default:
		return fmt.Errorf("expected bash or zsh")
	}
	return nil
}
