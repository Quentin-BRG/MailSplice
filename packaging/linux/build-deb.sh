#!/usr/bin/env bash
# Build a native Debian/Ubuntu package.
# This Source Code Form is subject to the Mozilla Public License, v. 2.0.
# See packaging/LICENSE-MPL-2.0.txt. Adapted from Weave's packaging pipeline.
#
#   packaging/linux/build-deb.sh <binary> <output-dir> <version> <amd64|arm64>
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
binary="${1:?usage: build-deb.sh <binary> <output-dir> <version> <arch>}"
outdir="${2:?usage: build-deb.sh <binary> <output-dir> <version> <arch>}"
version="${3:?usage: build-deb.sh <binary> <output-dir> <version> <arch>}"
arch="${4:?usage: build-deb.sh <binary> <output-dir> <version> <arch>}"
version="${version#v}"

case "$arch" in
  amd64|arm64) ;;
  *) echo "build-deb.sh: unsupported architecture $arch" >&2; exit 1 ;;
esac
case "$version" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "build-deb.sh: invalid version $version" >&2; exit 1 ;;
esac

deb_version="${version//-/\~}"
maintainer="${MAILSPLICE_DEB_MAINTAINER:-Quentin-BRG <Quentin-BRG@users.noreply.github.com>}"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
chmod 0755 "$stage"

install -d -m 0755 \
  "$stage/DEBIAN" \
  "$stage/usr/bin" \
  "$stage/usr/share/doc/mailsplice"
install -m 0755 "$binary" "$stage/usr/bin/mailsplice"
for name in LICENSE README.md NOTICE UPSTREAM.md THIRD_PARTY_NOTICES.md; do
  [ -f "$repo/$name" ] || continue
  install -m 0644 "$repo/$name" "$stage/usr/share/doc/mailsplice/$name"
done
install -m 0644 "$repo/packaging/LICENSE-MPL-2.0.txt" \
  "$stage/usr/share/doc/mailsplice/PACKAGING_LICENSE_MPL-2.0.txt"

cat >"$stage/usr/share/doc/mailsplice/copyright" <<'COPYRIGHT'
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: MailSplice
Source: https://github.com/Quentin-BRG/MailSplice

Files: *
Copyright: MailSplice and MailCli contributors
License: Apache-2.0
 The full Apache License 2.0 text is installed alongside this file as LICENSE.
 Additional dependency notices are installed as THIRD_PARTY_NOTICES.md.
COPYRIGHT
chmod 0644 "$stage/usr/share/doc/mailsplice/copyright"

cat >"$stage/changelog.Debian" <<CHANGELOG
mailsplice ($deb_version) stable; urgency=medium

  * MailSplice $version. See https://github.com/Quentin-BRG/MailSplice/releases
    for the full release notes.

 -- $maintainer  $(date -u -R)
CHANGELOG
gzip -9n <"$stage/changelog.Debian" >"$stage/usr/share/doc/mailsplice/changelog.Debian.gz"
rm "$stage/changelog.Debian"
chmod 0644 "$stage/usr/share/doc/mailsplice/changelog.Debian.gz"

installed_size="$(du -sk --exclude=DEBIAN "$stage" | cut -f1)"
cat >"$stage/DEBIAN/control" <<CONTROL
Package: mailsplice
Version: $deb_version
Architecture: $arch
Maintainer: $maintainer
Installed-Size: $installed_size
Depends: ca-certificates
Section: mail
Priority: optional
Homepage: https://github.com/Quentin-BRG/MailSplice
Description: Local-first mail CLI for people and their agents
 MailSplice provides one predictable command-line and JSON interface over
 ordinary IMAP/SMTP mailboxes, with operating-system keyring storage and a
 central policy gate for mailbox mutations.
CONTROL

cat >"$stage/DEBIAN/postinst" <<'POSTINST'
#!/bin/sh
set -e
if [ "$1" = "configure" ]; then
  if ! /usr/bin/mailsplice doctor --install >/dev/null 2>&1; then
    echo "mailsplice: the installation self-check failed." >&2
    /usr/bin/mailsplice doctor --install >&2 || true
    echo "mailsplice: please report this at" >&2
    echo "            https://github.com/Quentin-BRG/MailSplice/issues" >&2
    exit 1
  fi
fi
exit 0
POSTINST
chmod 0755 "$stage/DEBIAN/postinst"

mkdir -p "$outdir"
target="$outdir/mailsplice-linux-$arch.deb"
dpkg-deb --root-owner-group --build "$stage" "$target"
dpkg-deb --info "$target"
echo "build-deb.sh: $target"
