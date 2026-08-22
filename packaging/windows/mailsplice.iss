; Inno Setup definition for the unsigned, per-user MailSplice installer.
; This Source Code Form is subject to the Mozilla Public License, v. 2.0.
; See packaging/LICENSE-MPL-2.0.txt. Adapted from Weave's packaging pipeline.
;
; Installed layout:
;
;   %LOCALAPPDATA%\Programs\MailSplice\mailsplice.exe
;   %LOCALAPPDATA%\Programs\MailSplice\{LICENSE.txt,README.md,NOTICE,...}
;
; The stable AppId makes later installers upgrade this installation instead of
; creating a second entry in Windows Settings.

#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef AppFileVersion
  #define AppFileVersion "0.0.0"
#endif
#ifndef StageDir
  #define StageDir "stage"
#endif
#ifndef OutputDir
  #define OutputDir "dist"
#endif

[Setup]
AppId={{2E451BC1-2D11-4DAA-96E7-190EDBF24339}
AppName=MailSplice
AppVersion={#AppVersion}
AppVerName=MailSplice {#AppVersion}
AppPublisher=MailSplice contributors
AppPublisherURL=https://github.com/Quentin-BRG/MailSplice
AppSupportURL=https://github.com/Quentin-BRG/MailSplice/issues
AppUpdatesURL=https://github.com/Quentin-BRG/MailSplice/releases
VersionInfoVersion={#AppFileVersion}
VersionInfoTextVersion={#AppVersion}

PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
DefaultDirName={localappdata}\Programs\MailSplice
DisableProgramGroupPage=yes
DisableDirPage=auto
DisableReadyPage=no
UsePreviousAppDir=yes

Uninstallable=yes
UninstallDisplayName=MailSplice
UninstallDisplayIcon={app}\mailsplice.exe
ChangesEnvironment=yes

LicenseFile={#StageDir}\LICENSE.txt
WizardStyle=modern
OutputDir={#OutputDir}
OutputBaseFilename=MailSpliceSetup-x64
Compression=lzma2/max
SolidCompression=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Files]
Source: "{#StageDir}\mailsplice.exe";          DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\LICENSE.txt";             DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\PACKAGING_LICENSE_MPL-2.0.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\README.md";               DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\NOTICE";                  DestDir: "{app}"; Flags: ignoreversion skipifsourcedoesntexist
Source: "{#StageDir}\UPSTREAM.md";             DestDir: "{app}"; Flags: ignoreversion skipifsourcedoesntexist
Source: "{#StageDir}\THIRD_PARTY_NOTICES.md";  DestDir: "{app}"; Flags: ignoreversion skipifsourcedoesntexist

[Code]
const
  EnvironmentKey = 'Environment';

function InitializeSetup(): Boolean;
begin
  Result := True;
  if not IsWin64 then
  begin
    MsgBox('MailSplice requires 64-bit Windows.' + #13#10 +
           'This installer contains an x64 binary.', mbCriticalError, MB_OK);
    Result := False;
  end;
end;

function PathContains(const Paths, Value: string): Boolean;
begin
  Result := Pos(';' + Uppercase(Value) + ';', ';' + Uppercase(Paths) + ';') > 0;
end;

procedure EnvAddPath(const Value: string);
var
  Paths: string;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvironmentKey, 'Path', Paths) then
    Paths := '';
  if PathContains(Paths, Value) then
    exit;
  if Paths = '' then
    Paths := Value
  else
  begin
    if Paths[Length(Paths)] <> ';' then
      Paths := Paths + ';';
    Paths := Paths + Value;
  end;
  RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvironmentKey, 'Path', Paths);
end;

procedure EnvRemovePath(const Value: string);
var
  Paths: string;
  Position: Integer;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvironmentKey, 'Path', Paths) then
    exit;
  Position := Pos(';' + Uppercase(Value) + ';', ';' + Uppercase(Paths) + ';');
  if Position = 0 then
    exit;
  if Position = 1 then
    Delete(Paths, 1, Length(Value) + 1)
  else
    Delete(Paths, Position - 1, Length(Value) + 1);
  RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvironmentKey, 'Path', Paths);
end;

procedure RunSelfCheck();
var
  LogPath, Command: string;
  ResultCode: Integer;
begin
  LogPath := ExpandConstant('{app}\install-check.log');
  Command := '/C ""' + ExpandConstant('{app}\mailsplice.exe') +
             '" doctor --install > "' + LogPath + '" 2>&1"';
  if not Exec(ExpandConstant('{cmd}'), Command, '', SW_HIDE,
              ewWaitUntilTerminated, ResultCode) then
    ResultCode := -1;
  if ResultCode <> 0 then
    SuppressibleMsgBox(
      'MailSplice installed, but its self-check failed.' + #13#10#13#10 +
      'Details were written to:' + #13#10 + LogPath + #13#10#13#10 +
      'Please report this at https://github.com/Quentin-BRG/MailSplice/issues',
      mbCriticalError, MB_OK, IDOK);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
  begin
    EnvAddPath(ExpandConstant('{app}'));
    RunSelfCheck();
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    EnvRemovePath(ExpandConstant('{app}'));
end;

[UninstallDelete]
Type: files; Name: "{app}\install-check.log"
