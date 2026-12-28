#!/bin/sh
# Sourced by the release installer after the binary has been installed.
# Only write shell startup files; never source the user's configuration.
setup_quirklet_path() {
    [ "${QUIRKLET_NO_PATH:-0}" != 1 ] || return 0
    path_dir=$1
    case "$path_dir" in
        *:*|*'
'*) printf 'Cannot automatically add this directory to PATH: %s\n' "$path_dir" >&2; return 0 ;;
    esac

    # Keep the default portable if the user's home directory moves. Quote any
    # custom absolute path as a shell literal (including spaces and apostrophes).
    if [ "$path_dir" = "$HOME/.local/bin" ]; then
        path_literal='"$HOME/.local/bin"'
    else
        path_escaped=$(printf '%s' "$path_dir" | sed "s/'/'\\\\''/g")
        path_literal="'$path_escaped'"
    fi
    # Search active PATH assignments per file, not just the current process's PATH.
    # Recognize the common literal spellings of the default installation directory.
    contains_path() {
        [ -f "$1" ] || return 1
        assignments=$(grep -E '^[[:space:]]*((export|typeset)[[:space:]]+)?(PATH[[:space:]]*=|path[[:space:]]*=)' "$1" | sed 's/[[:space:]]#.*$//' || true)
        # Escape regex characters in directory strings. Require a path boundary
        # so ~/.local/bin-other does not count as ~/.local/bin.
        for candidate in "$path_dir"; do
            escaped=$(printf '%s' "$candidate" | sed 's/[][\.^$*+?(){}|]/\\&/g')
            printf '%s\n' "$assignments" | grep -Eq "${escaped}([[:space:]:\"'\)]|$)" && return 0
        done
        if [ "$path_dir" = "$HOME/.local/bin" ]; then
            printf '%s\n' "$assignments" | grep -Eq '(\$HOME|\$\{HOME\}|~)/\.local/bin([[:space:]:"'"'"'\)]|$)' && return 0
        fi
        return 1
    }
    path_marker="# Quirklet PATH: $path_literal"
    path_changed=0
    add_quirklet_path() {
        rc=$1
        if [ -L "$rc" ] || { [ -e "$rc" ] && [ ! -f "$rc" ]; }; then
            printf 'Skipping non-regular or symlinked shell config: %s\n' "$rc" >&2
            return 0
        fi
        if [ -f "$rc" ] && { grep -Fqx -- "$path_marker" "$rc" || contains_path "$rc"; }; then
            return 0
        fi
        if {
            printf '\n%s\n' "$path_marker"
            printf 'case ":${PATH-}:" in\n'
            printf '    *:%s:*) ;;\n' "$path_literal"
            printf '    *) export PATH=%s"${PATH:+:$PATH}" ;;\n' "$path_literal"
            printf 'esac\n# End Quirklet PATH\n'
        } >> "$rc"; then
            printf 'Added guarded PATH setup to %s\n' "$rc"
            path_changed=1
        else
            printf 'Could not update %s; add %s to PATH manually.\n' "$rc" "$path_dir" >&2
        fi
    }

    add_quirklet_path "$HOME/.bashrc"
    login_rc="$HOME/.bash_profile"
    # Creating .bash_profile changes Bash's startup precedence. Preserve the
    # previous login profile by sourcing it before the new guarded PATH block.
    if [ ! -e "$login_rc" ] && [ ! -L "$login_rc" ]; then
        prior_login=
        if [ -f "$HOME/.bash_login" ]; then prior_login=.bash_login
        elif [ -f "$HOME/.profile" ]; then prior_login=.profile
        fi
        if [ -n "$prior_login" ]; then
            if ! printf '# Preserve existing Bash login configuration\n[ ! -r "$HOME/%s" ] || . "$HOME/%s"\n' "$prior_login" "$prior_login" > "$login_rc"; then
                printf 'Could not create %s; existing login configuration left unchanged.\n' "$login_rc" >&2
            fi
        fi
    fi
    add_quirklet_path "$login_rc"
    add_quirklet_path "${ZDOTDIR:-$HOME}/.zshrc"
    if [ "$path_changed" = 1 ]; then
        printf 'Open a new terminal to use quirklet from PATH.\n'
    fi
}
