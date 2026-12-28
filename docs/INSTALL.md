# Install Quirklet

Quirklet is an experimental local-first memory pilot for coding agents. It has a
single Go binary, embedded dashboard, and no Python or GPU requirement.

## One-command install (recommended)

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh
```

By default, this installs the binary and experimental models only. To opt in to
agent hooks during installation, pass `codex`, `claude`, or `both`:

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh -s -- codex
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh -s -- claude
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh -s -- both
```

Run only the command for your desired integration. The installer detects your
OS and architecture, downloads the release and its SHA-256 manifest over HTTPS,
checks the selected archive, and installs it without sudo. It defaults to a
known published release (currently v0.9.4); maintainers update the default after
testing a new release. Override with a published version if desired:

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | QUIRKLET_VERSION=v0.9.4 sh
```

If you prefer to inspect the script before running it:

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh -o install-quirklet.sh
# Review install-quirklet.sh, then:
sh install-quirklet.sh
```

The release checksum protects against corruption, but is not a separate
signature or independent proof of authenticity. Trust the repository and review
the installer before executing it.

## Update an existing installation

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | sh -s -- update
```

The `update` argument requires an existing installation. It downloads the
maintainer-pinned release and verifies its checksum before staging any changes.
Re-running the ordinary installation command also upgrades an existing binary.
Use the same `QUIRKLET_BIN_DIR`, `QUIRKLET_HOME` and `QUIRKLET_PORT` as the original
installation. The installer preserves personas, preferences, activity and agent
hook configuration. If the managed service is running it stops and restarts it;
if it is stopped it stays stopped. An older foreground service (v0.8) must be
stopped manually before updating. An unrelated process on the selected port or
another service using the same home blocks the update. A previous executable is
kept at `$QUIRKLET_HOME/previous-quirklet` (default `~/.quirklet/previous-quirklet`)
for manual diagnosis; older binaries may not understand upgraded state formats.
The script does not automatically roll back data if the new service fails to start.
No automatic updates run in the background.

## Shell PATH setup (v0.9+)

The installer checks each of `~/.bashrc`, `~/.bash_profile` and
`$ZDOTDIR/.zshrc` (or `~/.zshrc`) using grep for existing PATH assignments and
managed blocks, regardless of the installing process's PATH. It adds a guarded
entry only where missing, creating files if needed. If `.bash_profile` did
not exist but `.bash_login` or `.profile` did, the new login profile sources
that previous configuration first. Existing contents are preserved, symlinked
and non-regular files are skipped, and the runtime guard prevents duplicate
PATH entries. Unusual startup scripts may need manual setup.

Open a new terminal after installation. An installer running in a child shell
cannot change the PATH of your currently open terminal. You can also run
`export PATH="$HOME/.local/bin:$PATH"` in that terminal if needed.

To leave shell configuration unchanged:

```sh
curl -fsSL https://raw.githubusercontent.com/quirklet/quirklet/main/install.sh | QUIRKLET_NO_PATH=1 sh
```

The uninstaller leaves these generic PATH entries intact because other tools
may use the same directory. You can remove the marked Quirklet block manually.

## Shell completion (v0.9.1+)

The installer generates Bash and Zsh completions from the CLI and adds guarded
loaders to the regular startup files listed above. Open a new terminal.
Completions include commands, subcommands, agents, preference styles, and
current persona names. For manual loading in an interactive shell:

```bash
source <(quirklet completion bash)
```

```zsh
source <(quirklet completion zsh)
```

Set `QUIRKLET_NO_COMPLETION=1` to skip this setup, or `QUIRKLET_NO_PATH=1` to
avoid changing startup files at all. The Zsh script initializes the standard
completion system if not already initialized and does not bypass its security
checks. Uninstall removes the generated scripts; the guarded loaders are inert.

## Verify agent hooks (v0.9.1+)

```sh
quirklet serve
quirklet hooks status codex
quirklet hooks status claude
quirklet hooks status both
```

This read-only check lists the user-level config file, validates the exact
managed `SessionStart` and `UserPromptSubmit` entries, and shows the most recent
recorded invocation of each event. Missing, stale, duplicate or invalid entries
return a nonzero exit status. Only check the host(s) you installed. To repair
managed entries, rerun `quirklet install codex` or `quirklet install claude`.

Configuration does not prove execution. Restart the agent, review the entries
in its `/hooks` UI (in Codex, trust the specific hooks you have reviewed), then
submit an ordinary prompt. Confirm a fresh `UserPromptSubmit` timestamp in the
status command or a new activity row in the local dashboard. A blank persona
may send no memory hint even when the hook ran successfully. Project/managed
settings or host policy can affect whether hooks run; the status command does
not inspect those settings or bypass trust requirements.

Starting with v0.9.2, the CLI and Quirklet Memory Lab dashboard show the
latest adapter start and result per host/event, separately from delivered
activity. Diagnostic results include:

- `started`: the executable reached the adapter.
- `invalid_payload` / `unsupported_event`: payload parsing or event validation failed.
- `token_unavailable`: the adapter could not read the local authentication token.
- `connection_failed`: the local HTTP request or response read failed.
- `service_rejected` / `service_error`: the service returned a non-success status.
- `invalid_response`: the service did not return a JSON object.
- `delivered`: the service accepted the event and returned a JSON object.

No start record after a new test means the adapter has not recorded its start
(or cannot write its diagnostic files). Check host hook approval, execution
environment and host logs. These are latest observations, not a complete trace
or proof of host policy; overlapping invocations can finish out of order.
Only fixed labels and timestamps are saved, in a fixed set of small files under
`QUIRKLET_HOME/hook-diagnostics` (default `~/.quirklet/hook-diagnostics`).
No prompt, session identifier, token, or raw error is written there. The hook
still fails open if delivery fails. Updates preserve existing hook commands.

See the [Codex hooks documentation](https://learn.chatgpt.com/docs/hooks) and
[Claude Code hooks documentation](https://code.claude.com/docs/en/hooks).

## Experimental Codex HTTP MCP hooks (v0.9.3+)

This opt-in path replaces the two command handlers with lifecycle-triggered
`mcp_tool` handlers using the local Streamable HTTP endpoint. It works only
where Codex permits local hooks and an existing MCP connection. Cloud
orchestration does not support local hook configuration; user-level MCP hooks
are not a workaround for host policy. SessionStart may occur before MCP connects.
CLI and desktop share user-level configuration by default.

1. Run `quirklet serve` and `quirklet hooks mcp-config`. Add the resulting
   `[mcp_servers.quirklet_hooks]` block to your Codex `config.toml`, merging
   any existing section rather than duplicating it. The output contains a
   dedicated local credential: keep it private and do not commit it.
2. Run `quirklet install codex --mcp`. This replaces Quirklet's command hooks
   (including an exact unmarked adapter command) without changing unrelated hooks.
3. Restart Codex, review and approve the new lifecycle hooks, start a local-only
   session, and submit a prompt. `quirklet hooks status codex` and the dashboard
   distinguish MCP handshake and tool delivery from the command adapter.

Rollback: `quirklet install codex` restores command hooks. To also remove the
MCP connection, run `codex mcp remove quirklet_hooks` and remove the local
`mcp-token` file from Quirklet's home. Don't remove or share the control token.
The MCP server exposes only lifecycle event tools and only listens on the local
service port. Raw prompts are processed transiently in memory and not retained.
This is experimental JSON-only MCP supporting the 2025 handshake revisions;
compatibility with the desktop runtime is not yet verified.

## Manual installation from a release

Download the archive for your OS and architecture from
https://github.com/quirklet/quirklet/releases. Download SHA256SUMS from the
same release and check the archive against the corresponding line before
extracting (Linux: `sha256sum`; macOS: `shasum -a 256`).
Extract, enter the extracted directory, and run:

```sh
./install.sh         # binary and models only
# Or choose explicit integration consent during installation:
./install.sh codex  # or claude, or both
# Open a new terminal:
quirklet serve
```

Open http://127.0.0.1:8741/ in a browser. In a separate terminal:

```sh
quirklet install codex
quirklet install claude
quirklet status
quirklet persona list
quirklet persona create work
quirklet persona use work
quirklet preference work snake_case
quirklet persona rename work professional
quirklet persona delete professional
```

Only install the integrations you actually intend to use. Restart the agent
after installation and review/approve hooks if the agent requests trust.
Quirklet does not bypass host permissions or automatically configure an agent.

`quirklet serve` starts the service in the background and returns after the
service is ready. `quirklet status`, `quirklet stop`, and `quirklet restart`
manage it; `quirklet serve --foreground` is available for debugging. Logs are
written to `~/.quirklet/service.log`. The service does not automatically start
at login or reboot. When the service is unreachable, hooks return an empty
result and the agent continues. Updates restart a running managed service. When upgrading from v0.8, stop the old foreground service with Ctrl-C first.

## Build from source (developers)

```sh
go build -o bin/quirklet ./cmd/quirklet
./bin/quirklet serve
```

## Removal

```sh
quirklet uninstall codex
quirklet uninstall claude
# From the extracted archive:
./uninstall.sh
```

The removal script stops the managed service and keeps local memory, experimental
models, and hook configuration backups. Manually remove ~/.quirklet only if
you want to delete that local data too.

Installation defaults to ~/.local/bin and ~/.quirklet. Set QUIRKLET_BIN_DIR
or QUIRKLET_HOME before installation to override. Keep the same QUIRKLET_HOME
in the service and agent environments. Agent hooks use the absolute path to the
installed executable. The integration respects CODEX_HOME and CLAUDE_CONFIG_DIR.

## Scope and trust

Fresh installations start with one persona named `default`, with no configured
preferences. The dashboard and CLI can create, switch, rename, delete, and edit
personas. Names accept letters, numbers, underscores, and hyphens (up to 48
characters); the last persona cannot be deleted. Deleting a persona also
removes its preferences and activity. An upgrade from v0.8 retains existing
personas, preferences, and activity. Persona switching is global for new hook
invocations and does not retract context already sent to an agent.

An optional cache-key naming preference can be set explicitly. Without one,
the installed writer model learns it from explicit naming requests and suggests
a style once confident (see `quirklet writer`). The service verifies each
model's SHA-256 against `models/manifest.json` at startup and runs without
learned suggestions if verification fails.

No cloud communication, telemetry, transcript access or raw prompt persistence.
The hook reads the submitted prompt in memory and sends only a relevance flag,
explicit-override flag, event type and hashed session ID to the local service.
State and recent activity are stored in ~/.quirklet/state.json; the last 500
events are retained and session applicability expires after 30 minutes on the
next hook. The loopback dashboard assumes other processes on your machine are
trusted (not an OS-user security boundary). Hooks use a local bearer token.
