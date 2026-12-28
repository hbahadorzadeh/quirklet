#!/bin/sh
# Quirklet's public release bootstrap. Can be run directly or piped to sh.
# No sudo, no source compilation, and no agent hooks unless explicitly requested.
set -eu

main() {
    # Pin a known published release; prereleases are not GitHub's "latest" release.
    version=${QUIRKLET_VERSION:-v0.9.4}
    case "$version" in
        v[0-9]*) ;;
        *) echo "Invalid QUIRKLET_VERSION (expected a release tag, e.g. v0.9.4)." >&2; exit 2 ;;
    esac
    case "$version" in
        *[!a-zA-Z0-9._-]*) echo "Invalid QUIRKLET_VERSION." >&2; exit 2 ;;
    esac
    if [ "$#" -gt 1 ]; then echo "Usage: install.sh [codex|claude|both|update]" >&2; exit 2; fi
    integration=${1:-}
    case "$integration" in
        ""|codex|claude|both|update) ;;
        -h|--help)
            echo "Usage: install.sh [codex|claude|both|update]"
            echo "Set QUIRKLET_VERSION, QUIRKLET_BIN_DIR or QUIRKLET_HOME to override defaults. Set QUIRKLET_NO_PATH=1 to skip shell profile changes (supported by v0.8.1+). Set QUIRKLET_NO_COMPLETION=1 to skip completion setup (v0.9.1+)."
            exit 0 ;;
        *) echo "Usage: install.sh [codex|claude|both|update]" >&2; exit 2 ;;
    esac

    case "$(uname -s)" in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) echo "Unsupported OS. Quirklet supports macOS and Linux." >&2; exit 1 ;;
    esac
    case "$(uname -m)" in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) echo "Unsupported architecture. Quirklet supports AMD64 and ARM64." >&2; exit 1 ;;
    esac
    for cmd in curl tar awk mktemp; do
        command -v "$cmd" >/dev/null 2>&1 || { echo "Missing required command: $cmd" >&2; exit 1; }
    done
    if command -v sha256sum >/dev/null 2>&1; then
        hash_file() { sha256sum "$1"; }
    elif command -v shasum >/dev/null 2>&1; then
        hash_file() { shasum -a 256 "$1"; }
    else
        echo "Install sha256sum or shasum to verify the archive." >&2
        exit 1
    fi

    name="quirklet-$version-$os-$arch"
    asset="$name.tar.gz"
    base="https://github.com/quirklet/quirklet/releases/download/$version"
    umask 077
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    trap 'exit 1' HUP INT TERM
    download() {
        curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 --retry 3 --connect-timeout 15 --max-time 180 "$base/$1" -o "$tmp/$1"
    }

    echo "Downloading Quirklet $version for $os/$arch..."
    download SHA256SUMS
    expected=$(awk -v asset="$asset" '
        $2 == asset || $2 == "*" asset {
            count++
            if (length($1) == 64 && $1 !~ /[^0-9a-fA-F]/) hash=tolower($1)
        }
        END {
            if (count != 1 || hash == "") exit 1
            print hash
        }' "$tmp/SHA256SUMS") || {
            echo "No unique valid checksum for $asset in release manifest." >&2; exit 1
        }
    download "$asset"
    actual=$(hash_file "$tmp/$asset")
    actual=${actual%% *}
    if [ "$actual" != "$expected" ]; then
        echo "SHA-256 checksum mismatch. Nothing installed." >&2
        exit 1
    fi
    echo "SHA-256 verified."
    tar -xzf "$tmp/$asset" -C "$tmp"
    if [ ! -x "$tmp/$name/install.sh" ] || [ ! -x "$tmp/$name/quirklet" ]; then
        echo "Invalid release archive." >&2
        exit 1
    fi
    if [ -n "$integration" ]; then
        "$tmp/$name/install.sh" "$integration"
    else
        "$tmp/$name/install.sh"
    fi
}

# Keep all side effects inside main: a truncated curl stream cannot execute it.
main "$@"
