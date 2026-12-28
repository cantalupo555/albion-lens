; Inno Setup script for the Windows installer. installer.sh compiles it.
; Defines: Version (0.9.0-rc.1), NumericVersion (0.9.0.0), SourceDir (folder
; with both programs), OutputDir and OutputName.

[Setup]
; Never change AppId: it is how a newer version finds and replaces this one.
AppId={{C5CB4B10-9306-46C1-8DC7-191AD8098CA9}
AppName=Albion Lens
AppVersion={#Version}
AppVerName=Albion Lens {#Version}
AppPublisher=cantalupo555
AppPublisherURL=https://github.com/cantalupo555/albion-lens
AppSupportURL=https://github.com/cantalupo555/albion-lens/issues
AppUpdatesURL=https://github.com/cantalupo555/albion-lens/releases
VersionInfoVersion={#NumericVersion}
DefaultDirName={autopf}\Albion Lens
DisableProgramGroupPage=yes
; Both programs need administrator rights to capture, so all users share them.
PrivilegesRequired=admin
; Includes Windows on ARM: it emulates amd64 programs.
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
ChangesEnvironment=yes
WizardStyle=modern
SetupIconFile=icon.ico
UninstallDisplayIcon={app}\Albion Lens.exe
Compression=lzma2
SolidCompression=yes
OutputDir={#OutputDir}
OutputBaseFilename={#OutputName}

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "ptbr"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"

[CustomMessages]
en.AddToPath=Allow running "albion-lens" from any terminal
ptbr.AddToPath=Permitir usar o comando "albion-lens" em qualquer terminal
en.TerminalShortcut=Albion Lens (terminal)
ptbr.TerminalShortcut=Albion Lens (terminal)
en.PathFailed=Windows did not allow reading or changing the PATH variable, so the "albion-lens" command was not added to the terminal or removed from it. Everything else was completed.
ptbr.PathFailed=O Windows não permitiu ler ou alterar a variável PATH, então o comando "albion-lens" não foi adicionado ao terminal nem removido dele. O restante foi concluído.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "addtopath"; Description: "{cm:AddToPath}"

[Files]
; albion-lens -gui looks for the GUI next to itself under this exact name.
Source: "{#SourceDir}\albion-lens.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\Albion Lens.exe"; DestDir: "{app}"; Flags: ignoreversion

[InstallDelete]
; The name of the GUI up to 0.9.0. This tries only once, so RemoveOldGui goes on.
; It stays here because it also makes Setup close the program when it is open.
Type: files; Name: "{app}\albion-lens-gui.exe"
; Inno Setup keeps the shortcut of an earlier installation by itself.
Type: files; Name: "{autodesktop}\Albion Lens.lnk"; Tasks: not desktopicon

[Icons]
; Windows expands %USERPROFILE% for whoever opens the shortcut. Program Files is
; no place for the files that -discover writes to the current folder.
Name: "{autoprograms}\Albion Lens"; Filename: "{app}\Albion Lens.exe"; WorkingDir: "%USERPROFILE%"
Name: "{autoprograms}\{cm:TerminalShortcut}"; Filename: "{app}\albion-lens.exe"; WorkingDir: "%USERPROFILE%"
Name: "{autodesktop}\Albion Lens"; Filename: "{app}\Albion Lens.exe"; WorkingDir: "%USERPROFILE%"; Tasks: desktopicon

[Run]
; runasoriginaluser opens the shortcut as the person at the screen, so it starts
; in their folder even when another account gave the administrator rights.
Filename: "{autoprograms}\Albion Lens.lnk"; Description: "{cm:LaunchProgram,Albion Lens}"; Flags: shellexec postinstall skipifsilent nowait runasoriginaluser

[Code]
const
  EnvironmentKey = 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment';

{ Returns where Dir starts in the list of folders, or 0. }
function FindInPath(Dir, Paths: String): Integer;
begin
  Result := Pos(';' + Uppercase(Dir) + ';', ';' + Uppercase(Paths) + ';');
end;

procedure WarnPathFailed(Reason: String);
begin
  Log('PATH: ' + Reason);
  SuppressibleMsgBox(CustomMessage('PathFailed'), mbError, MB_OK, IDOK);
end;

{ Without the current value, writing would erase everyone else's folders. }
function ReadPath(var Paths: String): Boolean;
begin
  Result := RegQueryStringValue(HKLM, EnvironmentKey, 'Path', Paths);
  if not Result then
    WarnPathFailed('could not be read');
end;

procedure WritePath(Paths: String);
begin
  if not RegWriteExpandStringValue(HKLM, EnvironmentKey, 'Path', Paths) then
    WarnPathFailed('could not be written');
end;

procedure RemoveFromPath(Dir: String);
var
  Paths: String;
  Start: Integer;
begin
  if not ReadPath(Paths) then
    exit;
  Start := FindInPath(Dir, Paths);
  if Start = 0 then
    exit;
  { Takes the separator before it too, or the one after it at the start. }
  if Start > 1 then
    Start := Start - 1;
  Delete(Paths, Start, Length(Dir) + 1);
  WritePath(Paths);
end;

procedure AddToPath(Dir: String);
var
  Paths: String;
begin
  if not ReadPath(Paths) then
    exit;
  if FindInPath(Dir, Paths) = 0 then
    WritePath(Paths + ';' + Dir);
end;

{ An antivirus may still be reading the old GUI when Setup deletes it. Waits a few
  seconds for it, and otherwise leaves the file for the next installation. }
procedure RemoveOldGui;
var
  OldGui: String;
  Tries: Integer;
begin
  OldGui := ExpandConstant('{app}\albion-lens-gui.exe');
  for Tries := 1 to 20 do
  begin
    if not FileExists(OldGui) then
      exit;
    if not DeleteFile(OldGui) then
      Log('Old GUI: in use, try ' + IntToStr(Tries));
    if FileExists(OldGui) then
      Sleep(500);
  end;
  if FileExists(OldGui) then
    Log('Old GUI: could not be deleted');
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep <> ssPostInstall then
    exit;
  RemoveOldGui;
  if WizardIsTaskSelected('addtopath') then
    AddToPath(ExpandConstant('{app}'))
  else
    RemoveFromPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
    RemoveFromPath(ExpandConstant('{app}'));
end;
