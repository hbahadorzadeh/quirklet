#!/bin/sh
# Run from an extracted Quirklet distribution. No sudo, no network requests.
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
prefix=${QUIRKLET_BIN_DIR:-"$HOME/.local/bin"}
data=${QUIRKLET_HOME:-"$HOME/.quirklet"}
mode=${1:-}
case "$mode" in ""|codex|claude|both|update) ;; *) echo "Usage: $0 [codex|claude|both|update]" >&2; exit 2;; esac
[ "$#" -le 1 ] || { echo "Expected at most one argument." >&2; exit 2; }
[ -x "$here/quirklet" ] && [ -f "$here/setup-path.sh" ] && [ -f "$here/setup-completion.sh" ] || { echo "Run the installer from an extracted release archive." >&2; exit 1; }
for file in manifest.json writer-primary.json writer-alternate.json; do
  [ -f "$here/models/$file" ] || { echo "Missing packaged model: $file" >&2; exit 1; }
done
if [ "$mode" = update ] && [ ! -x "$prefix/quirklet" ]; then
  echo "Quirklet is not installed at $prefix/quirklet. Run the normal installer first." >&2; exit 1
fi
umask 077
mkdir -p "$prefix" "$data/models"
case "$prefix" in /*) ;; *) prefix=$(CDPATH= cd -- "$prefix" && pwd);; esac
bin="$prefix/quirklet"
# Stage all replacement files before interrupting an existing service.
tmp=$(mktemp "$prefix/.quirklet.XXXXXX")
models_tmp=
resume=0
cleanup() {
  code=$?
  trap - EXIT HUP INT TERM
  if [ "$resume" = 1 ]; then
    echo "Attempting to resume the service after an interrupted install..." >&2
    "$bin" serve || echo "Could not resume Quirklet; run $bin serve manually." >&2
  fi
  rm -f "$tmp"
  if [ -n "$models_tmp" ]; then rm -rf "$models_tmp"; fi
  exit "$code"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
cp "$here/quirklet" "$tmp"
chmod 755 "$tmp"
models_tmp=$(mktemp -d "$data/.install.XXXXXX")
for file in manifest.json writer-primary.json writer-alternate.json; do
  cp "$here/models/$file" "$models_tmp/$file"
done
new_version=$("$tmp" version)
if [ -x "$bin" ]; then
  old_version=$("$bin" version 2>/dev/null || printf 'unknown')
  echo "Updating Quirklet $old_version -> $new_version"
  # The staged executable supports the authenticated lifecycle API. Stop refuses
  # to touch foreign/legacy services, so an occupied port cannot be hijacked.
  if "$tmp" status >/dev/null 2>&1; then
    "$tmp" stop
    resume=1
  else
    "$tmp" stop >/dev/null || { echo "Stop the existing service first, then retry." >&2; exit 1; }
  fi
  # Keep a private copy for manual recovery; never overwrite user state.
  cp -p "$bin" "$models_tmp/previous-quirklet"
  mv -f "$models_tmp/previous-quirklet" "$data/previous-quirklet"
fi
for file in manifest.json writer-primary.json writer-alternate.json; do
  mv -f "$models_tmp/$file" "$data/models/$file"
done
# Atomic replacement leaves existing hook paths and user configuration intact.
mv -f "$tmp" "$bin"
if [ "$resume" = 1 ]; then
  resume=0
  if ! "$bin" serve; then
    echo "Update installed, but the service could not restart. See $data/service.log and retry $bin serve." >&2
    exit 1
  fi
fi
case "$mode" in
  codex|claude) "$bin" install "$mode";;
  both) "$bin" install codex; "$bin" install claude;;
esac
echo "Installed $new_version at $bin"
echo "Start with: \"$bin\" serve"
echo "Dashboard: run quirklet dashboard and open the printed URL (it carries a local access token)."
. "$here/setup-path.sh"
setup_quirklet_path "$prefix"
. "$here/setup-completion.sh"
setup_quirklet_completion "$bin" "$data"
echo "If necessary, add $prefix to PATH. Models are experimental assets, not used by this runtime."
