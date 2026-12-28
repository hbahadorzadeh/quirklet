#!/bin/sh
# Test only temporary home directories, never real shell profiles.
set -eu
root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
. "$root/scripts/setup-path.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
original_path=$PATH
unset ZDOTDIR QUIRKLET_NO_PATH
export HOME="$tmp/home"
mkdir -p "$HOME"
printf '# existing bash config\n' > "$HOME/.bashrc"
printf '# existing zsh config\n' > "$HOME/.zshrc"
setup_quirklet_path "$HOME/.local/bin"
for rc in "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.zshrc"; do
    grep -Fq 'Quirklet PATH:' "$rc"
    sh -n "$rc"
    [ "$(PATH="$original_path" sh -c '. "$1"; . "$1"; printf "%s" "$PATH"' sh "$rc")" = "$HOME/.local/bin:$original_path" ]
done
setup_quirklet_path "$HOME/.local/bin"
for rc in "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.zshrc"; do
    [ "$(grep -c '^# Quirklet PATH:' "$rc")" = 1 ]
done
grep -Fxq '# existing bash config' "$HOME/.bashrc"
grep -Fxq '# existing zsh config' "$HOME/.zshrc"

export HOME="$tmp/login"
mkdir -p "$HOME" "$tmp/zdot"
export ZDOTDIR="$tmp/zdot"
printf '# existing login config\n' > "$HOME/.profile"
printf '# existing zsh config\n' > "$ZDOTDIR/.zshrc"
custom="$HOME/my tools/it's a bin"
setup_quirklet_path "$custom"
[ -f "$HOME/.bash_profile" ]
grep -Fq '$HOME/.profile' "$HOME/.bash_profile"
grep -Fxq '# existing login config' "$HOME/.profile"
for rc in "$HOME/.bash_profile" "$HOME/.bashrc" "$ZDOTDIR/.zshrc"; do
    sh -n "$rc"
    [ "$(PATH="$original_path" sh -c '. "$1"; . "$1"; printf "%s" "$PATH"' sh "$rc")" = "$custom:$original_path" ]
done
unset ZDOTDIR

export HOME="$tmp/skip"
mkdir -p "$HOME"
(QUIRKLET_NO_PATH=1; setup_quirklet_path "$HOME/.local/bin")
[ -z "$(ls -A "$HOME")" ]
# Per-file inspection is required even if the current shell already has PATH.
printf 'export PATH="$PATH:$HOME/.local/bin"\n' > "$HOME/.zshrc"
printf 'export PATH="$PATH:${HOME}/.local/bin"\n' > "$HOME/.bash_profile"
printf 'export PATH="$PATH:$HOME/.local/bin-other"\n' > "$HOME/.bashrc"
(PATH="$HOME/.local/bin:$original_path"; setup_quirklet_path "$HOME/.local/bin")
! grep -Fq 'Quirklet PATH:' "$HOME/.zshrc"
! grep -Fq 'Quirklet PATH:' "$HOME/.bash_profile"
grep -Fq 'Quirklet PATH:' "$HOME/.bashrc"
rm "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.zshrc"
printf '# external config\n' > "$tmp/external"
ln -s "$tmp/external" "$HOME/.bashrc"
setup_quirklet_path "$HOME/.local/bin"
[ "$(cat "$tmp/external")" = '# external config' ]
[ -L "$HOME/.bashrc" ]
grep -Fq "Quirklet PATH:" "$HOME/.bash_profile"
echo 'PATH setup tests passed'
