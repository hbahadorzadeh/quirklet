#!/bin/sh
# Generate completion files from the installed executable and register guarded
# loaders in regular startup files. Never execute the user's shell configuration.
setup_quirklet_completion() {
    [ "${QUIRKLET_NO_COMPLETION:-0}" != 1 ] || return 0
    completion_bin=$1
    completion_home=$2
    completion_home=$(CDPATH= cd -- "$completion_home" && pwd)
    completion_dir="$completion_home/completions"
    mkdir -p "$completion_dir"
    for completion_shell in bash zsh; do
        completion_tmp=$(mktemp "$completion_dir/.quirklet.XXXXXX")
        if "$completion_bin" completion "$completion_shell" > "$completion_tmp" && [ -s "$completion_tmp" ]; then
            mv -f "$completion_tmp" "$completion_dir/quirklet.$completion_shell"
        else
            rm -f "$completion_tmp"
            printf 'Could not generate %s completion.\n' "$completion_shell" >&2
            return 1
        fi
    done
    # QUIRKLET_NO_PATH has always meant leave shell configuration unchanged.
    if [ "${QUIRKLET_NO_PATH:-0}" = 1 ]; then return 0; fi
    add_completion_loader() {
        completion_rc=$1
        completion_file=$2
        if [ -L "$completion_rc" ] || { [ -e "$completion_rc" ] && [ ! -f "$completion_rc" ]; }; then
            printf 'Skipping completion registration in %s\n' "$completion_rc" >&2; return 0
        fi
        case "$completion_file" in *'
'*) printf 'Skipping completion path containing a newline.\n' >&2; return 0;; esac
        case "$completion_file" in
            "$HOME/.quirklet/"*) completion_literal='"$HOME/.quirklet/'"${completion_file#"$HOME/.quirklet/"}"'"' ;;
            *) completion_escaped=$(printf '%s' "$completion_file" | sed "s/'/'\\\\''/g"); completion_literal="'$completion_escaped'" ;;
        esac
        completion_marker="# Quirklet completion: $completion_literal"
        if [ -f "$completion_rc" ] && grep -Fqx -- "$completion_marker" "$completion_rc"; then return 0; fi
        if {
            printf '\n%s\n' "$completion_marker"
            printf 'case $- in *i*) [ ! -r %s ] || . %s ;; esac\n' "$completion_literal" "$completion_literal"
            printf '# End Quirklet completion\n'
        } >> "$completion_rc"; then
            printf 'Registered shell completion in %s\n' "$completion_rc"
        else
            printf 'Could not register shell completion in %s; source %s manually.\n' "$completion_rc" "$completion_file" >&2
        fi
    }
    add_completion_loader "$HOME/.bashrc" "$completion_dir/quirklet.bash"
    add_completion_loader "$HOME/.bash_profile" "$completion_dir/quirklet.bash"
    add_completion_loader "${ZDOTDIR:-$HOME}/.zshrc" "$completion_dir/quirklet.zsh"
}
