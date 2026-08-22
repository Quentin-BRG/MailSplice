param(
  [string]$Version = $(if ($env:MAILSPLICE_VERSION) { $env:MAILSPLICE_VERSION } else { "latest" }),
  [string]$InstallDir = $(if ($env:MAILSPLICE_INSTALL_DIR) { $env:MAILSPLICE_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\MailSplice" }),
  [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$Repo = if ($env:MAILSPLICE_REPO) { $env:MAILSPLICE_REPO } else { "Quentin-BRG/MailSplice" }
$BaseUrlOverride = if ($env:MAILSPLICE_BASE_URL) { $env:MAILSPLICE_BASE_URL } else { "" }
$DoUninstall = $Uninstall -or ($env:MAILSPLICE_UNINSTALL -in @("1", "true", "TRUE", "yes", "YES"))

function Get-MailSpliceArchitecture {
  switch ([System.Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture.ToString().ToLowerInvariant()) {
    "x64" { return "amd64" }
    "arm64" { return "arm64" }
    default { throw "unsupported architecture: $([System.Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture)" }
  }
}

function Update-UserPath([string]$Directory, [bool]$Remove) {
  $parts = @([Environment]::GetEnvironmentVariable("Path", "User") -split ";" | Where-Object { $_ -and $_ -ne $Directory })
  if (-not $Remove) { $parts += $Directory }
  [Environment]::SetEnvironmentVariable("Path", ($parts -join ";"), "User")
}

$Target = Join-Path $InstallDir "mailsplice.exe"
if ($DoUninstall) {
  if (Test-Path -LiteralPath $Target) { Remove-Item -LiteralPath $Target -Force }
  if ((Test-Path -LiteralPath $InstallDir) -and -not (Get-ChildItem -LiteralPath $InstallDir -Force)) {
    Remove-Item -LiteralPath $InstallDir -Force
  }
  Update-UserPath $InstallDir $true
  Write-Host "MailSplice removed. Mailbox configuration, keyring credentials, policy and audit data were preserved."
  exit 0
}

$Arch = Get-MailSpliceArchitecture
$Asset = "mailsplice_windows_$Arch.zip"
if ($BaseUrlOverride) {
  $BaseUrl = $BaseUrlOverride.TrimEnd("/")
} elseif ($Version -eq "latest") {
  $BaseUrl = "https://github.com/$Repo/releases/latest/download"
} else {
  $BaseUrl = "https://github.com/$Repo/releases/download/$Version"
}

$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("mailsplice-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TempDir | Out-Null
try {
  $Archive = Join-Path $TempDir $Asset
  $ChecksumFile = Join-Path $TempDir "SHA256SUMS"
  Write-Host "Installing MailSplice from $Repo ($Version) for windows/$Arch"
  Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $Archive
  Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile $ChecksumFile

  $Expected = Get-Content $ChecksumFile |
    ForEach-Object { $_.Trim() } |
    Where-Object { $_ -match "\s\*?$([regex]::Escape($Asset))$" } |
    ForEach-Object { ($_ -split "\s+")[0].ToLowerInvariant() } |
    Select-Object -First 1
  if (-not $Expected) { throw "SHA256SUMS has no entry for $Asset" }
  $Actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $Archive).Hash.ToLowerInvariant()
  if ($Actual -ne $Expected) { throw "checksum mismatch for $Asset" }

  Expand-Archive -LiteralPath $Archive -DestinationPath $TempDir -Force
  $Source = Join-Path $TempDir "mailsplice.exe"
  if (-not (Test-Path -LiteralPath $Source)) { throw "$Asset does not contain mailsplice.exe" }
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  Copy-Item -LiteralPath $Source -Destination $Target -Force
  Update-UserPath $InstallDir $false

  & $Target doctor --install
  Write-Host "Installed: $Target"
  Write-Host "A new terminal will see 'mailsplice' on PATH. Start with: mailsplice account add"
} finally {
  if (Test-Path -LiteralPath $TempDir) { Remove-Item -LiteralPath $TempDir -Recurse -Force -ErrorAction SilentlyContinue }
}
