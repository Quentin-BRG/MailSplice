#!/usr/bin/env bash
# Build the unsigned MailSplice-macos-universal.pkg.
# This Source Code Form is subject to the Mozilla Public License, v. 2.0.
# See packaging/LICENSE-MPL-2.0.txt. Adapted from Weave's packaging pipeline.
#
#   packaging/macos/build-pkg.sh <universal-binary> <output-dir> <version>
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
here="$repo/packaging/macos"
binary="${1:?usage: build-pkg.sh <universal-binary> <output-dir> <version>}"
outdir="${2:?usage: build-pkg.sh <universal-binary> <output-dir> <version>}"
version="${3:?usage: build-pkg.sh <universal-binary> <output-dir> <version>}"
version="${version#v}"
identifier=com.github.quentin-brg.mailsplice

case "$version" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "build-pkg.sh: invalid version $version" >&2; exit 1 ;;
esac

architectures="$(lipo -archs "$binary")"
case " $architectures " in
  *" arm64 "*) ;;
  *) echo "build-pkg.sh: $binary has no arm64 slice (found: $architectures)" >&2; exit 1 ;;
esac
case " $architectures " in
  *" x86_64 "*) ;;
  *) echo "build-pkg.sh: $binary has no x86_64 slice (found: $architectures)" >&2; exit 1 ;;
esac
echo "build-pkg.sh: MailSplice is universal ($architectures)"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
root="$work/root"

install -d -m 0755 \
  "$root/usr/local/bin" \
  "$root/usr/local/share/doc/mailsplice"
install -m 0755 "$binary" "$root/usr/local/bin/mailsplice"

for name in LICENSE README.md NOTICE UPSTREAM.md THIRD_PARTY_NOTICES.md; do
  [ -f "$repo/$name" ] || continue
  install -m 0644 "$repo/$name" "$root/usr/local/share/doc/mailsplice/$name"
done
install -m 0644 "$repo/packaging/LICENSE-MPL-2.0.txt" \
  "$root/usr/local/share/doc/mailsplice/PACKAGING_LICENSE_MPL-2.0.txt"

scripts="$work/scripts"
install -d -m 0755 "$scripts"
install -m 0755 "$here/scripts/postinstall" "$scripts/postinstall"

pkgbuild \
  --root "$root" \
  --identifier "$identifier" \
  --version "$version" \
  --install-location / \
  --scripts "$scripts" \
  "$work/mailsplice-component.pkg"

resources="$work/resources"
install -d -m 0755 "$resources"
install -m 0644 "$here/resources/welcome.html" "$resources/welcome.html"
install -m 0644 "$here/resources/conclusion.html" "$resources/conclusion.html"
install -m 0644 "$repo/LICENSE" "$resources/LICENSE.txt"

distribution="$work/distribution.xml"
sed -e "s|@VERSION@|$version|g" -e "s|@IDENTIFIER@|$identifier|g" \
  "$here/distribution.xml" >"$distribution"

mkdir -p "$outdir"
target="$outdir/MailSplice-macos-universal.pkg"
productbuild \
  --distribution "$distribution" \
  --package-path "$work" \
  --resources "$resources" \
  "$target"

pkgutil --check-signature "$target" 2>&1 || true
echo "build-pkg.sh: $target (unsigned, not notarized)"
