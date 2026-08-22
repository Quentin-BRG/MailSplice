# Packaging

MailSplice publishes native installers and portable archives from the same tag.
Nothing is released until every native package has built and its supported
installation flow has passed.

This packaging pipeline is adapted from
[Weave](https://github.com/Quentin-BRG/weave). The files under `packaging/` and
the Release workflow remain available under the file-level
[Mozilla Public License 2.0](LICENSE-MPL-2.0.txt); MailSplice's application code
remains Apache-2.0.

| Asset | Tooling | Role |
| --- | --- | --- |
| `MailSpliceSetup-x64.exe` | Inno Setup 6 | Per-user Windows installer, no administrator required |
| `MailSplice-macos-universal.pkg` | `lipo`, `pkgbuild`, `productbuild` | Universal Apple silicon + Intel package |
| `mailsplice-linux-amd64.deb` | `dpkg-deb` | Debian/Ubuntu amd64 package |
| `mailsplice-linux-arm64.deb` | `dpkg-deb` | Debian/Ubuntu arm64 package |
| `mailsplice_<os>_<arch>.zip/.tar.gz` | Go cross-build | Portable fallback for every supported OS/architecture |

The Windows and macOS installers are unsigned. No signing or notarization secret
is referenced by the repository. Release checksums are generated only after all
ten promised assets exist.

## Installation layouts

```text
Windows  %LOCALAPPDATA%\Programs\MailSplice\mailsplice.exe
macOS    /usr/local/bin/mailsplice
Linux    /usr/bin/mailsplice
```

All native installers run `mailsplice doctor --install`. The Windows workflow
also verifies the user `PATH` and uninstall entry; the macOS workflow checks both
Mach-O slices; the Linux workflow installs and removes the amd64 `.deb` and
inspects the arm64 package without attempting to execute it on an amd64 runner.

## Local builds

```powershell
# Windows, after building mailsplice.exe and installing Inno Setup 6
packaging/windows/build.ps1 -Binary mailsplice.exe -OutputDir dist -Version 1.0.1
```

```bash
# macOS, after creating a universal binary with lipo
packaging/macos/build-pkg.sh dist/mailsplice-universal dist 1.0.1

# Linux
packaging/linux/build-deb.sh dist/mailsplice dist 1.0.1 amd64
```

The Release workflow can be rehearsed without publishing through
`workflow_dispatch`: choose a branch or commit plus the version to embed.
