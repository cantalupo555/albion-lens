# Installs, upgrades and uninstalls the Windows installer silently. Run it as
# administrator on a disposable machine: it changes Program Files and PATH.
# The programs of the two installers must differ, to tell an upgrade apart.
# Usage: installer.test.ps1 <setup> <tui> <gui> <newer-setup> <newer-tui> <newer-gui> <newer-version> <folder with wpcap.dll and Packet.dll>
param(
  [Parameter(Mandatory)][string]$Setup,
  [Parameter(Mandatory)][string]$Tui,
  [Parameter(Mandatory)][string]$Gui,
  [Parameter(Mandatory)][string]$NewerSetup,
  [Parameter(Mandatory)][string]$NewerTui,
  [Parameter(Mandatory)][string]$NewerGui,
  [Parameter(Mandatory)][string]$NewerVersion,
  [Parameter(Mandatory)][string]$NpcapDlls
)
$ErrorActionPreference = 'Stop'

$app = "$env:ProgramFiles\Albion Lens"
$menu = "$env:ProgramData\Microsoft\Windows\Start Menu\Programs"
$desktop = "$env:PUBLIC\Desktop\Albion Lens.lnk"
$system = [Environment]::SystemDirectory
$environment = 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment'

$log = Join-Path $env:TEMP 'albion-lens-setup.log'
function Assert($condition, $message) { if (-not $condition) { throw "FAIL: $message" } }
function Get-RawPath {
  (Get-Item $environment).GetValue('Path', '', 'DoNotExpandEnvironmentNames')
}
function Get-Entry {
  @(Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*' |
    Where-Object { $_.PSObject.Properties['DisplayName'] -and $_.DisplayName -like 'Albion Lens*' })
}
function Invoke-Silently($file, $options) {
  $all = @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', "/LOG=`"$log`"") + $options
  $process = Start-Process $file -ArgumentList $all -Wait -PassThru
  if ($process.ExitCode -ne 0) { Get-Content $log -Tail 40; throw "FAIL: $file exited with $($process.ExitCode)" }
}
function Invoke-Program($file, $options) {
  # Windows PowerShell 5.1 turns what a program writes to stderr into an error.
  $ErrorActionPreference = 'Continue'
  $output = & $file @options 2>&1 | ForEach-Object { "$_" } | Out-String
  [pscustomobject]@{ Output = $output.Trim(); Status = $LASTEXITCODE }
}
function Assert-Installed($step, $expectedTui, $expectedGui, [switch]$WithoutOptions) {
  foreach ($pair in @(@($expectedTui, 'albion-lens.exe'), @($expectedGui, 'albion-lens-gui.exe'))) {
    $installed = Join-Path $app $pair[1]
    Assert (Test-Path $installed) "${step}: $installed is missing"
    Assert ((Get-FileHash $installed).Hash -eq (Get-FileHash $pair[0]).Hash) "${step}: $installed is not $($pair[0])"
  }
  $shell = New-Object -ComObject WScript.Shell
  $links = @(@("$menu\Albion Lens.lnk", 'albion-lens-gui.exe'), @("$menu\Albion Lens (terminal).lnk", 'albion-lens.exe'))
  $path = $original
  if ($WithoutOptions) {
    Assert (-not (Test-Path $desktop)) "${step}: the desktop shortcut is still there"
  } else {
    $links += , @($desktop, 'albion-lens-gui.exe')
    $path = "$original;$app"
  }
  Assert ((Get-RawPath) -eq $path) "${step}: PATH is $(Get-RawPath)"
  # The Windows default. As plain text, entries such as %SystemRoot% would break.
  Assert ((Get-Item $environment).GetValueKind('Path') -eq 'ExpandString') "${step}: PATH is not an expandable string"
  foreach ($pair in $links) {
    $file = $pair[0]
    Assert (Test-Path $file) "${step}: no $file"
    $link = $shell.CreateShortcut($file)
    Assert ($link.TargetPath -eq (Join-Path $app $pair[1])) "${step}: $file opens $($link.TargetPath)"
    Assert ($link.WorkingDirectory -eq '%USERPROFILE%') "${step}: $file starts in $($link.WorkingDirectory)"
  }
  Assert ((Get-Entry).Count -eq 1) "${step}: want one entry in the installed apps, got $((Get-Entry).Count)"
}

$original = Get-RawPath
Assert ((Get-Entry).Count -eq 0) 'Albion Lens is already installed'
Assert (-not (Test-Path "$system\Npcap") -and -not (Test-Path "$system\wpcap.dll")) 'Npcap or WinPcap is already installed'
Assert (-not (Test-Path "$system\Packet.dll")) 'Packet.dll is already installed'
Assert ((Get-FileHash $Tui).Hash -ne (Get-FileHash $NewerTui).Hash) 'both installers have the same TUI'
Assert ((Get-FileHash $Gui).Hash -ne (Get-FileHash $NewerGui).Hash) 'both installers have the same GUI'

# A silent installation shows no page and tells nobody about the new PATH, so
# these are read from the script.
$script = Get-Content "$PSScriptRoot\installer.iss"
Assert ($script -contains 'ChangesEnvironment=yes') 'open programs would not learn about the new PATH'
Assert (@($script -match '^Filename: "https://npcap\.com/.*; Flags: shellexec postinstall skipifsilent nowait runasoriginaluser; Check: NpcapMissing$').Count -eq 1) 'the Npcap page must be offered only when it is missing'
Assert (@($script -match '^Filename: .*Albion Lens\.lnk.*; Flags: shellexec postinstall skipifsilent nowait runasoriginaluser; Check: not NpcapMissing$').Count -eq 1) 'the program must be offered only when Npcap is there'
Assert ($script -contains '  if (CurPageID <> wpFinished) or not NpcapMissing then') 'the last page must ask for Npcap only when it is missing'
'ok (options for the last page)'

Invoke-Silently $Setup @()
Assert-Installed 'install' $Tui $Gui
'ok (install)'

Invoke-Silently $NewerSetup @()
Assert-Installed 'upgrade' $NewerTui $NewerGui
Assert ((Get-Entry)[0].DisplayVersion -eq $NewerVersion) "upgrade: version is $((Get-Entry)[0].DisplayVersion)"
# The version in the properties of the file has four numbers and no suffix.
foreach ($file in $Setup, $NewerSetup) {
  $version = (Get-Item $file).VersionInfo.FileVersion.Trim()
  Assert ($version -eq "$NewerVersion.0") "${file}: file version is $version"
}
'ok (upgrade)'

# Installing again without the options must undo them.
Invoke-Silently $NewerSetup @('/TASKS=""')
Assert-Installed 'no options' $NewerTui $NewerGui -WithoutOptions
'ok (no options)'
Invoke-Silently $NewerSetup @('/TASKS="desktopicon,addtopath"')
Assert-Installed 'options again' $NewerTui $NewerGui
'ok (options again)'

# Without the Npcap driver -list may fail, so compare what the GUI says when it
# is started directly and through the TUI.
$direct = Invoke-Program "$app\albion-lens-gui.exe" @('-list')
$through = Invoke-Program "$app\albion-lens.exe" @('-gui', '-list')
Assert ($direct.Output -ne '') 'the installed GUI printed nothing'
Assert ($direct.Output -eq $through.Output) "albion-lens -gui did not run the GUI: $($through.Output)"
Assert ($direct.Status -eq $through.Status) "albion-lens -gui exited with $($through.Status), the GUI with $($direct.Status)"
'ok (both programs run)'

# Npcap always puts its files in System32\Npcap. Its WinPcap-compatible mode
# also puts them in System32. The programs must load them from either one, and
# the installer must agree. There is no driver here, so -list may still fail.
function Assert-Npcap($step, $found) {
  $list = Invoke-Program "$app\albion-lens.exe" @('-list')
  "$step ($($list.Status)): $($list.Output)"
  Assert (($list.Output -notlike "*couldn't load wpcap.dll*") -eq $found) "${step}: want the library loaded: $found"
  Invoke-Silently $NewerSetup @('/TASKS="desktopicon,addtopath"')
  $want = if ($found) { 'Npcap: found' } else { 'Npcap: missing' }
  Assert (@(Select-String -Path $log -Pattern $want -SimpleMatch).Count -eq 1) "${step}: the installer did not log '$want'"
}
# The tests of other parts have the libraries in PATH, which must not count.
# System32\Npcap is not added either: the programs look there by themselves.
$originalPath = $env:PATH
$env:PATH = ($env:PATH -split ';' | Where-Object { $_ -and -not (Test-Path (Join-Path $_ 'wpcap.dll')) }) -join ';'
Assert (($env:PATH -split ';').TrimEnd('\') -notcontains "$system\Npcap") 'Npcap is in PATH, which would hide where the programs look'
try {
  Assert-Npcap 'without Npcap' $false
  New-Item -ItemType Directory "$system\Npcap" | Out-Null
  Copy-Item "$NpcapDlls\wpcap.dll", "$NpcapDlls\Packet.dll" "$system\Npcap"
  Assert-Npcap 'Npcap without the WinPcap mode' $true
  Move-Item "$system\Npcap\wpcap.dll", "$system\Npcap\Packet.dll" $system
  Assert-Npcap 'only the WinPcap files' $true
} finally {
  # None of them was there before, as checked at the start.
  Remove-Item "$system\wpcap.dll", "$system\Packet.dll", "$system\Npcap" -Recurse -ErrorAction SilentlyContinue
  $env:PATH = $originalPath
}
'ok (Npcap found where it can be loaded)'

# Windows ignores case in folders, so the entry is neither added twice nor kept.
# A folder that only starts with the same name is another one.
$similar = "$original;$app Old;$($app.ToLower())"
Set-ItemProperty $environment Path $similar -Type ExpandString
Invoke-Silently $NewerSetup @('/TASKS="addtopath"')
Assert ((Get-RawPath) -eq $similar) "other case: PATH is $(Get-RawPath)"
Invoke-Silently $NewerSetup @('/TASKS=""')
Assert ((Get-RawPath) -eq "$original;$app Old") "similar folder: PATH is $(Get-RawPath)"
'ok (other case and similar folder in PATH)'

# A PATH that cannot be read must stay as it is, with a warning. A silent
# installation writes the message to the log instead of showing it.
$warnings = @{
  en = 'Windows did not allow reading or changing the PATH variable, so the "albion-lens" command was not added to the terminal or removed from it.'
  ptbr = 'O Windows não permitiu ler ou alterar a variável PATH, então o comando "albion-lens" não foi adicionado ao terminal nem removido dele.'
}
function Assert-Warned($step, $language, $reason) {
  Assert (@(Select-String -Path $log -Pattern $reason -SimpleMatch).Count -eq 1) "${step}: no reason in the log"
  Assert (@(Select-String -Path $log -Pattern $warnings[$language] -SimpleMatch).Count -eq 1) "${step}: no message for the user"
}
Set-ItemProperty $environment Path ([byte[]](1, 2, 3)) -Type Binary
try {
  foreach ($case in @(@('en', '/TASKS="addtopath"'), @('ptbr', '/TASKS=""'))) {
    $language, $options = $case
    Invoke-Silently $NewerSetup @("/LANG=$language", $options)
    Assert ((Get-Item $environment).GetValueKind('Path') -eq 'Binary') "unreadable PATH, ${options}: it was replaced"
    Assert (((Get-Item $environment).GetValue('Path') -join ',') -eq '1,2,3') "unreadable PATH, ${options}: it was changed"
    Assert-Warned "unreadable PATH, $options" $language 'PATH: could not be read'
  }
} finally {
  Set-ItemProperty $environment Path $original -Type ExpandString
}
'ok (unreadable PATH)'

# The same when Windows does not allow writing it.
function Set-WriteDenied([bool]$denied) {
  $key = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey($environment.Substring('HKLM:\'.Length), 'ReadWriteSubTree', 'ChangePermissions, ReadPermissions')
  $administrators = New-Object Security.Principal.SecurityIdentifier 'S-1-5-32-544'
  $rule = New-Object Security.AccessControl.RegistryAccessRule $administrators, 'SetValue', 'Deny'
  $access = $key.GetAccessControl('Access')
  if ($denied) { $access.AddAccessRule($rule) } else { $access.RemoveAccessRuleSpecific($rule) }
  $key.SetAccessControl($access)
  $key.Close()
}
try {
  foreach ($case in @(@('ptbr', $original, '/TASKS="addtopath"'), @('en', "$original;$app", '/TASKS=""'))) {
    $language, $path, $options = $case
    Set-ItemProperty $environment Path $path -Type ExpandString
    Set-WriteDenied $true
    try { Invoke-Silently $NewerSetup @("/LANG=$language", $options) } finally { Set-WriteDenied $false }
    Assert ((Get-RawPath) -eq $path) "protected PATH, ${options}: PATH is $(Get-RawPath)"
    Assert-Warned "protected PATH, $options" $language 'PATH: could not be written'
  }
} finally {
  Set-ItemProperty $environment Path $original -Type ExpandString
}
'ok (protected PATH)'

# The installer adds its folder at the end, but others may move it.
Set-ItemProperty $environment Path "$app;$original" -Type ExpandString
# Everything must be there, or its removal would prove nothing.
Invoke-Silently $NewerSetup @('/TASKS="desktopicon,addtopath"')
Assert (Test-Path $desktop) 'before uninstall: no desktop shortcut'
Assert ((Get-RawPath) -eq "$app;$original") "before uninstall: PATH is $(Get-RawPath)"

# The uninstaller continues in a copy of itself, so wait for the folder to go.
Invoke-Silently "$app\unins000.exe" @()
for ($i = 0; $i -lt 60 -and ((Test-Path $app) -or (Get-Entry).Count); $i++) { Start-Sleep -Milliseconds 500 }
Assert (-not (Test-Path $app)) "uninstall: $app is still there"
Assert ((Get-Entry).Count -eq 0) 'uninstall: still in the installed apps'
Assert (-not (Get-ChildItem $menu -Filter 'Albion Lens*')) 'uninstall: a Start menu shortcut is still there'
Assert (-not (Test-Path $desktop)) 'uninstall: the desktop shortcut is still there'
Assert ((Get-RawPath) -eq $original) "uninstall: PATH is $(Get-RawPath)"
Assert ((Get-Item $environment).GetValueKind('Path') -eq 'ExpandString') 'uninstall: PATH is no longer an expandable string'
'ok (uninstall)'
# Without Npcap -list fails, and its status would become the one of this script.
exit 0
