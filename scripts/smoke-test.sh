#!/bin/sh
set -eu
archive=${1:?Usage: smoke-test.sh path/to/archive.tar.gz}
tmp=$(mktemp -d)
bin=
cleanup() { if [ -n "$bin" ] && [ -x "$bin" ]; then "$bin" stop >/dev/null 2>&1 || true; fi; rm -rf "$tmp"; }
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
tar -xzf "$archive" -C "$tmp"
pkg=$(find "$tmp" -maxdepth 1 -type d -name 'quirklet-*' | head -n 1)
export HOME="$tmp/home" QUIRKLET_HOME="$tmp/state" CODEX_HOME="$tmp/codex" CLAUDE_CONFIG_DIR="$tmp/claude" QUIRKLET_BIN_DIR="$tmp/bin" QUIRKLET_PORT="${QUIRKLET_TEST_PORT:-18741}"
mkdir -p "$HOME" "$CODEX_HOME" "$CLAUDE_CONFIG_DIR"
printf '{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo keep"}]}]}}\n' > "$CODEX_HOME/hooks.json"
printf '{"env":{"KEEP":"yes"}}\n' > "$CLAUDE_CONFIG_DIR/settings.json"
if "$pkg/install.sh" update; then echo "Update accepted missing installation" >&2; exit 1; fi
"$pkg/install.sh" both
bin="$QUIRKLET_BIN_DIR/quirklet"
"$bin" serve
"$bin" serve
"$bin" status
"$bin" hooks status both
[ "$("$bin" persona list)" = "$(printf '* default\tnone')" ]
url="http://127.0.0.1:$QUIRKLET_PORT/"
"$bin" dashboard | grep -Eq "^${url}#token=[0-9a-f]{64}$"
curl -fsS "$url" | grep -q 'Quirklet Memory Lab'
# Data endpoints require the local token, even with a same-origin header.
[ "$(curl -s -o /dev/null -w '%{http_code}' "${url}state")" = 401 ]
[ "$(curl -s -o /dev/null -w '%{http_code}' -H "Origin: http://127.0.0.1:$QUIRKLET_PORT" -H 'Content-Type: application/json' -d '{"persona":"default"}' "${url}persona/delete")" = 401 ]
authget() { curl -fsS -H "Authorization: Bearer $(cat "$QUIRKLET_HOME/token")" "$1"; }
input='{"hook_event_name":"UserPromptSubmit","session_id":"smoke","prompt":"cache key for a garden"}'
printf '%s' "$input" | "$bin" hook codex | grep -qx '{}'
"$bin" preference default kebab-case
printf '%s' "$input" | "$bin" hook codex | grep -q 'kebab-case'
"$bin" persona create reviewer
# Verify generated shell scripts and dynamic arguments without loading real profiles.
for shell in bash zsh; do [ -s "$QUIRKLET_HOME/completions/quirklet.$shell" ]; done
for rc in "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.zshrc"; do grep -Fq 'Quirklet completion:' "$rc"; done
PATH="$QUIRKLET_BIN_DIR:$PATH" bash --noprofile --norc -c '. "$QUIRKLET_HOME/completions/quirklet.bash"; COMP_WORDS=(quirklet persona use rev); COMP_CWORD=3; _quirklet_complete; [[ "${COMPREPLY[*]}" = reviewer ]]'
if command -v zsh >/dev/null 2>&1; then
  PATH="$QUIRKLET_BIN_DIR:$PATH" zsh -f -c 'compdef(){ :; }; compadd(){ print -rl -- "${candidates[@]}"; }; . "$QUIRKLET_HOME/completions/quirklet.zsh"; words=(quirklet persona use rev); CURRENT=4; PREFIX=rev; [[ "$(_quirklet)" = reviewer ]]'
fi
"$bin" preference reviewer snake_case
"$bin" persona use reviewer
printf '%s' "$input" | "$bin" hook claude | grep -q 'snake_case'
printf '%s' '{"hook_event_name":"UserPromptSubmit","session_id":"smoke","prompt":"cache key in camelCase"}' | "$bin" hook claude | grep -qx '{}'
"$bin" preference reviewer kebab-case
printf '%s' "$input" | "$bin" hook claude | grep -q 'kebab-case'
! grep -q 'garden' "$QUIRKLET_HOME/state.json"
"$bin" hooks status codex | grep -q 'UserPromptSubmit:.*delivered'
printf '%s' '{"secret":"PRIVATE_SMOKE_SENTINEL"' | "$bin" hook codex | grep -qx '{}'
"$bin" hooks status codex | grep -q 'unknown:.*invalid_payload'
authget "${url}diagnostics" | grep -q 'invalid_payload'
! grep -r -q 'PRIVATE_SMOKE_SENTINEL\|garden' "$QUIRKLET_HOME/hook-diagnostics"
"$bin" hooks status claude | grep -q "Last observed UserPromptSubmit: 20"
# Scoped preferences: general at session start, triggered per prompt, project-limited.
"$bin" remember "Prefer table-driven tests" --when test
"$bin" remember "Use pnpm in this repo" --when install --project "$tmp/repo"
"$bin" remember "Answer tersely"
"$bin" prefs | grep -q 'Prefer table-driven tests'
printf '%s' '{"hook_event_name":"SessionStart","source":"startup","session_id":"p"}' | "$bin" hook claude | grep -q 'Answer tersely'
printf '%s' '{"hook_event_name":"UserPromptSubmit","session_id":"p","prompt":"write unit tests PRIVATE_PREF"}' | "$bin" hook claude | grep -q 'table-driven'
printf '%s' '{"hook_event_name":"UserPromptSubmit","session_id":"p","prompt":"install deps","cwd":"/elsewhere"}' | "$bin" hook claude | grep -qx '{}'
printf '%s' "{\"hook_event_name\":\"UserPromptSubmit\",\"session_id\":\"p\",\"prompt\":\"install deps\",\"cwd\":\"$tmp/repo/sub\"}" | "$bin" hook claude | grep -q 'pnpm'
! grep -q 'PRIVATE_PREF\|elsewhere' "$QUIRKLET_HOME/state.json"
for id in $("$bin" prefs | awk '/^  [0-9a-f]{8}  /{print $1}'); do "$bin" forget "$id"; done
"$bin" prefs | grep -q '0 preference'
"$bin" mcp-config claude 2>/dev/null | grep -q '/mcp/memory'
# Learned memory: the installed service verifies and runs the packaged writer.
grep -q 'Learned memory: writer-primary' "$QUIRKLET_HOME/service.log"
"$bin" persona create learner
"$bin" persona use learner
learn='{"hook_event_name":"UserPromptSubmit","session_id":"l","prompt":"cache key in camelCase PRIVATE_LEARN"}'
ask='{"hook_event_name":"UserPromptSubmit","session_id":"l","prompt":"name the cache key"}'
printf '%s' "$learn" | "$bin" hook claude >/dev/null
printf '%s' "$ask" | "$bin" hook claude | grep -qx '{}'
for i in 1 2 3 4; do printf '%s' "$learn" | "$bin" hook claude >/dev/null; done
printf '%s' "$ask" | "$bin" hook claude | grep -q 'camelCase naming (learned'
"$bin" writer | grep -q 'Suggesting camelCase'
"$bin" writer shadow
printf '%s' "$ask" | "$bin" hook claude | grep -qx '{}'
"$bin" writer on
! grep -q 'PRIVATE_LEARN' "$QUIRKLET_HOME/state.json"
"$bin" writer reset
"$bin" writer | grep -q '0 feedback events'
"$bin" persona use reviewer
"$bin" persona delete learner
# Opt-in MCP uses a separate credential and the same memory pipeline, then
# restores CLI integration before the update regression test.
"$bin" hooks mcp-config > "$tmp/mcp-config.toml"
grep -Fq 'url = "http://127.0.0.1:' "$tmp/mcp-config.toml"
"$bin" install codex --mcp
"$bin" hooks status codex | grep -q 'UserPromptSubmit (mcp)'
mcp_request() {
  curl -fsS -H "Authorization: Bearer $(cat "$QUIRKLET_HOME/mcp-token")" -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d "$1" "${url}mcp"
}
mcp_request '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}' | grep -q 'protocolVersion'
mcp_request '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"user_prompt_submit","arguments":{"session_id":"smoke-mcp","prompt":"cache key private_mcp_text"}}}' | grep -q 'kebab-case'
"$bin" hooks status codex | grep -q 'MCP UserPromptSubmit:.*delivered'
! grep -q private_mcp_text "$QUIRKLET_HOME/state.json"
"$bin" install codex
"$bin" hooks status codex | grep -q 'UserPromptSubmit (command)'
# A running update must keep state and integration configuration byte-for-byte.
cp "$QUIRKLET_HOME/state.json" "$tmp/state-before.json"
cp "$CODEX_HOME/hooks.json" "$tmp/codex-before.json"
cp "$CLAUDE_CONFIG_DIR/settings.json" "$tmp/claude-before.json"
"$pkg/install.sh" update
"$bin" status
cmp "$tmp/state-before.json" "$QUIRKLET_HOME/state.json"
cmp "$tmp/codex-before.json" "$CODEX_HOME/hooks.json"
cmp "$tmp/claude-before.json" "$CLAUDE_CONFIG_DIR/settings.json"
for rc in "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.zshrc"; do [ "$(grep -c '^# Quirklet completion:' "$rc")" = 1 ]; done
[ -x "$QUIRKLET_HOME/previous-quirklet" ]
"$bin" stop
"$pkg/install.sh" update
if "$bin" status; then echo "Offline update unexpectedly started the service" >&2; exit 1; fi
printf '%s' "$input" | "$bin" hook codex | grep -qx '{}'
"$bin" hooks status codex | grep -q 'UserPromptSubmit:.*connection_failed'
"$bin" serve
"$bin" restart
"$bin" status
"$bin" persona rename reviewer work
"$bin" persona list | grep -q "work"
printf '%s' "$input" | "$bin" hook claude | grep -q 'kebab-case'
"$bin" persona delete work
[ "$("$bin" persona list)" = "$(printf '* default\tkebab-case')" ]
"$pkg/uninstall.sh"
if curl -fsS --max-time 1 "$url" >/dev/null 2>&1; then echo "Service still running after uninstall" >&2; exit 1; fi
grep -q 'echo keep' "$CODEX_HOME/hooks.json"
grep -q '"KEEP": "yes"' "$CLAUDE_CONFIG_DIR/settings.json"
! grep -q quirklet-managed "$CODEX_HOME/hooks.json"
! grep -q quirklet-managed "$CLAUDE_CONFIG_DIR/settings.json"
[ ! -e "$bin" ] && [ -f "$QUIRKLET_HOME/state.json" ]
[ ! -e "$QUIRKLET_HOME/completions/quirklet.bash" ]
[ ! -e "$QUIRKLET_HOME/completions/quirklet.zsh" ]
echo "Release smoke test passed"
