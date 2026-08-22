#!/bin/sh
set -eu

repo="${MAILSPLICE_REPO:-Quentin-BRG/MailSplice}"
version="${MAILSPLICE_VERSION:-latest}"
install_dir="${MAILSPLICE_INSTALL_DIR:-$HOME/.local/bin}"
base_url_override="${MAILSPLICE_BASE_URL:-}"
uninstall="${MAILSPLICE_UNINSTALL:-0}"

usage() {
  cat <<'EOF'
MailSplice portable installer

Usage: install.sh [--version <tag>] [--install-dir <dir>] [--uninstall]

Environment overrides:
  MAILSPLICE_REPO=owner/repo
  MAILSPLICE_VERSION=v1.0.0
  MAILSPLICE_INSTALL_DIR=$HOME/.local/bin
  MAILSPLICE_BASE_URL=https://example.invalid/release-assets
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --version) version="${2:?missing --version value}"; shift 2 ;;
    --install-dir) install_dir="${2:?missing --install-dir value}"; shift 2 ;;
    --uninstall) uninstall=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

target="$install_dir/mailsplice"
if [ "$uninstall" = "1" ] || [ "$uninstall" = "true" ]; then
  rm -f -- "$target"
  echo "MailSplice removed. Mailbox configuration, keyring credentials, policy and audit data were preserved."
  exit 0
fi

for required in curl tar install; do
  command -v "$required" >/dev/null 2>&1 || { echo "required command not found: $required" >&2; exit 1; }
done

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "unsupported OS: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

asset="mailsplice_${os}_${arch}.tar.gz"
if [ -n "$base_url_override" ]; then
  base_url="${base_url_override%/}"
elif [ "$version" = "latest" ]; then
  base_url="https://github.com/${repo}/releases/latest/download"
else
  base_url="https://github.com/${repo}/releases/download/${version}"
fi

tmpdir="$(mktemp -d)"
cleanup() { rm -rf -- "$tmpdir"; }
trap cleanup EXIT HUP INT TERM
archive="$tmpdir/$asset"
checksums="$tmpdir/SHA256SUMS"

echo "Installing MailSplice from $repo ($version) for $os/$arch"
curl -fsSL "$base_url/$asset" -o "$archive"
curl -fsSL "$base_url/SHA256SUMS" -o "$checksums"
expected="$(awk -v file="$asset" '$2 == file || $2 == "*" file { print $1; exit }' "$checksums")"
[ -n "$expected" ] || { echo "SHA256SUMS has no entry for $asset" >&2; exit 1; }
if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$archive" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  actual="$(shasum -a 256 "$archive" | awk '{print $1}')"
else
  echo "SHA-256 verifier not found (sha256sum or shasum is required)" >&2
  exit 1
fi
[ "$actual" = "$expected" ] || { echo "checksum mismatch for $asset" >&2; exit 1; }

tar -xzf "$archive" -C "$tmpdir"
[ -f "$tmpdir/mailsplice" ] || { echo "$asset does not contain mailsplice" >&2; exit 1; }
mkdir -p "$install_dir"
install -m 0755 "$tmpdir/mailsplice" "$target"
"$target" doctor --install

echo "Installed: $target"
case ":$PATH:" in
  *":$install_dir:"*) echo "Start with: mailsplice account add" ;;
  *) echo "Add $install_dir to PATH, then run: mailsplice account add" ;;
esac
