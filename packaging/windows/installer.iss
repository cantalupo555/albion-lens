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
; Includes Windows on ARM: it emulates amd64 programs, and Npcap serves them.
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
ChangesEnvironment=yes
WizardStyle=modern
SetupIconFile=icon.ico
UninstallDisplayIcon={app}\albion-lens-gui.exe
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
en.GetNpcap=Open the Npcap download page
ptbr.GetNpcap=Abrir a página de download do Npcap
en.NpcapMissing=Albion Lens is installed, but it still needs Npcap to read the game traffic.%n%nDownload and install Npcap, then open Albion Lens. The default options of Npcap are fine.
ptbr.NpcapMissing=O Albion Lens foi instalado, mas ainda precisa do Npcap para ler os dados do jogo.%n%nBaixe e instale o Npcap e depois abra o Albion Lens. As opções padrão do Npcap já servem.
en.PathFailed=Windows did not allow reading or changing the PATH variable, so the "albion-lens" command was not added to the terminal or removed from it. Everything else was completed.
ptbr.PathFailed=O Windows não permitiu ler ou alterar a variável PATH, então o comando "albion-lens" não foi adicionado ao terminal nem removido dele. O restante foi concluído.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "addtopath"; Description: "{cm:AddToPath}"

[Files]
; albion-lens -gui looks for the GUI next to itself under this exact name.
Source: "{#SourceDir}\albion-lens.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\albion-lens-gui.exe"; DestDir: "{app}"; Flags: ignoreversion

[InstallDelete]
; Inno Setup keeps the shortcut of an earlier installation by itself.
Type: files; Name: "{autodesktop}\Albion Lens.lnk"; Tasks: not desktopicon

[Icons]
; Windows expands %USERPROFILE% for whoever opens the shortcut. Program Files is
; no place for the files that -discover writes to the current folder.
Name: "{autoprograms}\Albion Lens"; Filename: "{app}\albion-lens-gui.exe"; WorkingDir: "%USERPROFILE%"
Name: "{autoprograms}\{cm:TerminalShortcut}"; Filename: "{app}\albion-lens.exe"; WorkingDir: "%USERPROFILE%"
Name: "{autodesktop}\Albion Lens"; Filename: "{app}\albion-lens-gui.exe"; WorkingDir: "%USERPROFILE%"; Tasks: desktopicon

[Run]
; The free Npcap may not be bundled or installed silently.
Filename: "https://npcap.com/#download"; Description: "{cm:GetNpcap}"; Flags: shellexec postinstall skipifsilent nowait runasoriginaluser; Check: NpcapMissing
; runasoriginaluser opens the shortcut as the person at the screen, so it starts
; in their folder even when another account gave the administrator rights.
Filename: "{autoprograms}\Albion Lens.lnk"; Description: "{cm:LaunchProgram,Albion Lens}"; Flags: shellexec postinstall skipifsilent nowait runasoriginaluser; Check: not NpcapMissing

[Code]
const
  EnvironmentKey = 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment';

function NpcapMissing: Boolean;
begin
  { gopacket loads the first one, which every Npcap installation has. The
    second one comes from the WinPcap-compatible mode or from WinPcap. }
  Result := not FileExists(ExpandConstant('{sys}\Npcap\wpcap.dll')) and
    not FileExists(ExpandConstant('{sys}\wpcap.dll'));
end;

procedure CurPageChanged(CurPageID: Integer);
var
  OldHeight: Integer;
begin
  if (CurPageID <> wpFinished) or not NpcapMissing then
    exit;
  OldHeight := WizardForm.FinishedLabel.Height;
  WizardForm.FinishedLabel.Caption := CustomMessage('NpcapMissing');
  WizardForm.FinishedLabel.AdjustHeight;
  { The text is longer than the default one, so the options below move down. }
  WizardForm.RunList.Top := WizardForm.RunList.Top + WizardForm.FinishedLabel.Height - OldHeight;
end;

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

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep <> ssPostInstall then
    exit;
  if NpcapMissing then
    Log('Npcap: missing')
  else
    Log('Npcap: found');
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
