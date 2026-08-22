# Build MailSpliceSetup-x64.exe with Inno Setup 6.
# This Source Code Form is subject to the Mozilla Public License, v. 2.0.
# See packaging/LICENSE-MPL-2.0.txt. Adapted from Weave's packaging pipeline.
#
#     pwsh packaging/windows/build.ps1 `
#       -Binary dist/mailsplice.exe -OutputDir dist -Version 1.0.1
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Binary,
    [Parameter(Mandatory = $true)][string]$OutputDir,
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$Repo
)

$ErrorActionPreference = 'Stop'

if (-not $Repo) {
    $Repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
}
$Binary = (Resolve-Path $Binary).Path
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
$OutputDir = (Resolve-Path $OutputDir).Path

$displayVersion = $Version.TrimStart('v')
if ($displayVersion -notmatch '^\d+\.\d+\.\d+([-.+][0-9A-Za-z.-]+)?$') {
    throw "invalid MailSplice version '$Version'"
}
$fileVersion = ($displayVersion -split '[-+]')[0]
Write-Output "build.ps1: packaging MailSplice $displayVersion (file version $fileVersion)"

$stage = Join-Path ([System.IO.Path]::GetTempPath()) ("mailsplice-stage-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $stage | Out-Null

try {
    Copy-Item -LiteralPath $Binary -Destination (Join-Path $stage 'mailsplice.exe')
    Copy-Item -LiteralPath (Join-Path $Repo 'LICENSE') -Destination (Join-Path $stage 'LICENSE.txt')
    Copy-Item -LiteralPath (Join-Path $Repo 'packaging\LICENSE-MPL-2.0.txt') `
        -Destination (Join-Path $stage 'PACKAGING_LICENSE_MPL-2.0.txt')
    foreach ($name in @('README.md', 'NOTICE', 'UPSTREAM.md', 'THIRD_PARTY_NOTICES.md')) {
        $source = Join-Path $Repo $name
        if (Test-Path -LiteralPath $source) {
            Copy-Item -LiteralPath $source -Destination (Join-Path $stage $name)
        }
    }

    $isccPath = $null
    $onPath = Get-Command ISCC.exe -ErrorAction SilentlyContinue
    if ($onPath) {
        $isccPath = $onPath.Source
    } else {
        $roots = @(
            "${env:ProgramFiles(x86)}\Inno Setup 6",
            "${env:ProgramFiles}\Inno Setup 6",
            "$env:LOCALAPPDATA\Programs\Inno Setup 6"
        )
        foreach ($hive in @(
            'HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall',
            'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall',
            'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall'
        )) {
            $key = Join-Path $hive 'Inno Setup 6_is1'
            if (Test-Path -LiteralPath $key) {
                $location = (Get-ItemProperty $key -ErrorAction SilentlyContinue).InstallLocation
                if ($location) { $roots = @($location) + $roots }
            }
        }
        foreach ($root in $roots) {
            $candidate = Join-Path $root 'ISCC.exe'
            if (Test-Path -LiteralPath $candidate) {
                $isccPath = (Resolve-Path $candidate).Path
                break
            }
        }
    }
    if (-not $isccPath) {
        throw @'
Inno Setup 6 was not found. Install it with:

    winget install --id JRSoftware.InnoSetup --scope user

Only ISCC.exe is required; a per-user install is sufficient.
'@
    }

    Write-Output "build.ps1: using $isccPath"
    & $isccPath `
        "/DAppVersion=$displayVersion" `
        "/DAppFileVersion=$fileVersion" `
        "/DStageDir=$stage" `
        "/DOutputDir=$OutputDir" `
        (Join-Path $Repo 'packaging\windows\mailsplice.iss')
    if ($LASTEXITCODE -ne 0) { throw "ISCC failed with $LASTEXITCODE" }
} finally {
    Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
}

$installer = Join-Path $OutputDir 'MailSpliceSetup-x64.exe'
if (-not (Test-Path -LiteralPath $installer)) { throw "expected $installer" }
Write-Output "build.ps1: $installer ($((Get-Item $installer).Length) bytes, unsigned)"
