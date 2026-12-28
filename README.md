# Quirklet

Local-first personal memory for AI agents, starting with Codex and Claude Code.

Quirklet runs a small Go service on your computer, automatically attaches relevant
preferences to supported agent hooks, and gives you control of the memory and
active persona through a minimal local dashboard. No account or cloud service
required.

**Experimental pilot:** user-managed personas, explicit scoped preferences, and
one learned preference family (cache-key naming) driven by the packaged neural
writer. The writer is a small frozen network: it runs locally on structured
feedback events and never sees prompt text.

## Quick start

Install Quirklet on macOS or Linux (ARM64 or AMD64) with one command:

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh
```

To also install the Codex or Claude Code integration, pass `codex`, `claude`, or
`both` after `sh -s --`:

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh -s -- both
```

The installer detects your system, downloads the pinned release and checks its
SHA-256 checksum before extracting it. No sudo, Python or Go required.
The installer also configures Bash/Zsh PATH entries when needed
(opt out with `QUIRKLET_NO_PATH=1`). Open a new terminal after installation.

```sh
quirklet serve
```

To update an existing installation without changing its agent integrations:

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh -s -- update
```

A running managed service is restarted; offline installations stay offline.
See [installation and removal](docs/INSTALL.md) for version overrides, manual
installation and building from source.

In another terminal:
```sh
quirklet install codex
quirklet install claude
quirklet status
quirklet hooks status codex
quirklet persona list
quirklet persona create work
quirklet persona use work
quirklet preference work snake_case
quirklet persona rename work professional
quirklet persona delete professional
```

`quirklet serve` starts a detached service. Use `quirklet status`, `quirklet stop`,
`quirklet restart`, or `quirklet serve --foreground` for debugging.

The installer registers Bash and Zsh tab completion; open a new terminal.
Use `quirklet hooks status codex` or `quirklet hooks status claude` to inspect
managed hook configuration, recent activity and adapter diagnostics. Review and
approve Codex hooks in the host before starting a new session. The dashboard
also reports the last adapter invocation and outcome for each supported event,
including malformed payloads, local token failures and service connectivity.
Diagnostics are bounded to a fixed set of small local files in
`~/.quirklet/hook-diagnostics/` (or `QUIRKLET_HOME`); they never contain prompt
text, session IDs, tokens, or raw errors. No record means the new adapter has
not recorded an invocation, or could not write the diagnostics; it does not
prove that the host never tried to launch it.

Run `quirklet dashboard` and open the printed URL (it carries a local access
token; the bare address shows a locked page). Use only the integration you
want. Restart your agent and approve hooks if prompted.

## Scoped preferences (v0.10, in development)

Save what you want every agent to know, with the scope you choose:

```sh
quirklet remember "Prefer table-driven tests in Go" --when test,unit test
quirklet remember "This repo uses pnpm, not npm" --when install --here
quirklet remember "Skip the changelog today" --for 8h
quirklet remember "Answer tersely, no preamble"     # no triggers: every session
quirklet prefs
quirklet forget ID
```

Preferences without triggers are added at session start; preferences with
triggers only to prompts that mention one of them. `--here`/`--project` limit a
preference to a directory tree, `--for` makes it a temporary exception. The hook
adapter sends only truncated hashes of prompt words and directories to the
service; prompt text and paths are never sent or stored.

Agents can propose preferences through the optional memory tools
(`quirklet mcp-config claude` or `quirklet mcp-config codex`). Proposals stay
pending until you run `quirklet prefs approve ID` or approve them in the
dashboard, so text in a file or web page cannot silently persist instructions
into later sessions.

## Learned memory (v0.11, in development)

For cache-key naming, Quirklet keeps a personal memory matrix per persona,
updated by the packaged neural writer (`writer-primary`; set
`QUIRKLET_WRITER=writer-alternate` to compare). Feedback events are structured
and contain no prompt text:

- you ask for a style for a cache key ("cache key in camelCase"): positive
  outcome for that style;
- you override a style Quirklet suggested in the same session: negative outcome
  for the suggestion;
- `quirklet preference NAME STYLE`: lasting declaration;
- a new session: end of task, temporary memory cleared.

An explicit default always wins. Without one, a learned suggestion is sent,
labelled tentative, only once the matrix is confident (about four consistent
choices). The matrix is a replay of the retained event log, so it is rebuilt
when the model changes.

```sh
quirklet writer            # scores, margin and what would be suggested
quirklet writer shadow     # keep learning, never suggest
quirklet writer off        # stop learning
quirklet writer reset      # forget the matrix of the active persona
```

Remove integrations with `quirklet uninstall codex` or
`quirklet uninstall claude`.

Experimental HTTP MCP transport (Codex local-only sessions):
see [MCP hook setup and rollback](docs/INSTALL.md#experimental-codex-http-mcp-hooks-v093).
Command hooks remain the default.

## Repository

| Path | Purpose |
| --- | --- |
| cmd/quirklet | CLI and hook adapter |
| internal/local | Local service, persistent state and dashboard |
| internal/integration | Agent config installers |
| install.sh | One-command GitHub release installer |
| scripts | Release packaging, install/removal and model verification |
| release/models | Two portable, checksummed experimental writer checkpoints |


## Development

```sh
go test ./...
go vet ./...
python3 scripts/check-models.py
scripts/package.sh v0.9.0 darwin arm64
```

CI builds macOS and Linux releases for ARM64 and AMD64. Version tags with a
`v` prefix publish prereleases and SHA-256 checksums. No proprietary model or
private data is bundled with the executable.

## Privacy and limitations

Local-only by default. No chat collection or analytics, no automatic model
training, no cloud sync, no account system. The service is a single-user pilot,
not a hardened multi-user daemon. Persona defaults are editable; explicit
requests always win in matched pilot scenarios. Real-world model adherence is
not yet measured. See [installation and scope](docs/INSTALL.md).
