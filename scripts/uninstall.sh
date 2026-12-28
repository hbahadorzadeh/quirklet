#!/bin/sh
# Remove only managed hook entries and the installed binary; preserve all memory.
set -eu
prefix=${QUIRKLET_BIN_DIR:-"$HOME/.local/bin"}
bin="$prefix/quirklet"
data=${QUIRKLET_HOME:-"$HOME/.quirklet"}
if [ -x "$bin" ]; then
 "$bin" stop
 "$bin" uninstall codex
 "$bin" uninstall claude
 rm -f "$bin"
else
 echo "Binary not found. Use an extracted release binary to uninstall agent hooks if needed."
fi
rm -f "$data/completions/quirklet.bash" "$data/completions/quirklet.zsh"
echo "The managed service is stopped. Shell PATH and guarded completion loaders are preserved."
echo "Local state, models and config backups were preserved."
