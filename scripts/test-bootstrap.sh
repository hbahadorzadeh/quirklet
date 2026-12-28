#!/bin/sh
# Offline installer tests with deterministic download fixtures.
set -eu
cd "$(dirname "$0")/.."
root=$PWD
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
mkdir -p "$tmp/fake" "$tmp/assets"
cat > "$tmp/fake/uname" <<'STUB'
#!/bin/sh
case "$1" in -s) echo "$TEST_OS";; -m) echo "$TEST_ARCH";; *) exit 1;; esac
STUB
cat > "$tmp/fake/curl" <<'STUB'
#!/bin/sh
set -eu
while [ "$#" -gt 0 ]; do
  case "$1" in
    https://github.com/quirklet/quirklet/releases/download/*) asset=${1##*/}; shift;;
    -o) path=$2; shift 2;;
    *) shift;;
  esac
done
cp "$TEST_ASSETS/$asset" "$path"
STUB
chmod +x "$tmp/fake/uname" "$tmp/fake/curl"
export PATH="$tmp/fake:$PATH" TEST_ASSETS="$tmp/assets" QUIRKLET_VERSION=v0.9.0
export TEST_OUTPUT="$tmp/result"
# Make the packaged installer record the chosen platform and optional argument.
for platform in darwin-amd64 darwin-arm64 linux-amd64 linux-arm64; do
  name="quirklet-v0.9.0-$platform"
  mkdir -p "$tmp/$name"
  cat > "$tmp/$name/install.sh" <<'STUB'
#!/bin/sh
printf '%s %s\n' "$(basename "$(dirname "$0")")" "${1:-none}" > "$TEST_OUTPUT"
STUB
  printf '#!/bin/sh\nexit 0\n' > "$tmp/$name/quirklet"
  chmod +x "$tmp/$name/install.sh" "$tmp/$name/quirklet"
  tar -czf "$TEST_ASSETS/$name.tar.gz" -C "$tmp" "$name"
done
(
  cd "$TEST_ASSETS"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum *.tar.gz > SHA256SUMS
  else
    shasum -a 256 *.tar.gz > SHA256SUMS
  fi
)

check() {
  export TEST_OS="$1" TEST_ARCH="$2"
  expected=$3
  shift 3
  sh "$root/install.sh" "$@"
  [ "$(cat "$TEST_OUTPUT")" = "$expected" ] || exit 1
}
check Darwin arm64 "quirklet-v0.9.0-darwin-arm64 none"
check Darwin x86_64 "quirklet-v0.9.0-darwin-amd64 codex" codex
check Linux aarch64 "quirklet-v0.9.0-linux-arm64 claude" claude
check Linux x86_64 "quirklet-v0.9.0-linux-amd64 both" both
check Linux x86_64 "quirklet-v0.9.0-linux-amd64 update" update
# An invalid or corrupted release must fail before invoking the packaged installer.
rm -f "$TEST_OUTPUT"
printf 'tamper' >> "$TEST_ASSETS/quirklet-v0.9.0-linux-amd64.tar.gz"
if sh "$root/install.sh" both; then echo "Tampered archive accepted" >&2; exit 1; fi
[ ! -e "$TEST_OUTPUT" ]
: > "$TEST_ASSETS/SHA256SUMS"
if sh "$root/install.sh"; then echo "Missing checksum accepted" >&2; exit 1; fi
[ ! -e "$TEST_OUTPUT" ]
export TEST_OS=FreeBSD
if sh "$root/install.sh"; then echo "Unsupported platform accepted" >&2; exit 1; fi
[ ! -e "$TEST_OUTPUT" ]
echo "Bootstrap tests passed"
