# Goes through the pages of the Windows installer and checks the last one. Run it as administrator on a disposable machine with a
# desktop. It saves a picture of each page and of both last pages.
# Usage: installer-pages.test.ps1 <setup> <picture folder>
param(
  [Parameter(Mandatory)][string]$Setup,
  [Parameter(Mandatory)][string]$Pictures
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
Add-Type @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
public static class Win {
  public struct Rect { public int Left, Top, Right, Bottom; }
  delegate bool Callback(IntPtr window, IntPtr data);
  [DllImport("user32.dll")] static extern bool EnumWindows(Callback callback, IntPtr data);
  [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr parent, Callback callback, IntPtr data);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr window, StringBuilder text, int size);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern IntPtr SendMessage(IntPtr window, int message, IntPtr size, StringBuilder text);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr window, int message, IntPtr a, IntPtr b);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr window);
  [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr window);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr window, out Rect rect);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr window);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  public static string Class(IntPtr w) { var s = new StringBuilder(256); GetClassName(w, s, 256); return s.ToString(); }
  public static string[] Items(IntPtr list) {
    var items = new string[(int)SendMessage(list, 0x018B, IntPtr.Zero, null)]; // LB_GETCOUNT
    for (int i = 0; i < items.Length; i++) {
      var s = new StringBuilder(4096);
      SendMessage(list, 0x0189, (IntPtr)i, s); // LB_GETTEXT
      items[i] = s.ToString();
    }
    return items;
  }
  [DllImport("oleacc.dll")] static extern int AccessibleObjectFromWindow(IntPtr window, int id, ref Guid type, [MarshalAs(UnmanagedType.Interface)] out object found);
  // An option of a list tells only screen readers whether it is checked.
  public static bool Checked(IntPtr list, int number) {
    var type = new Guid("618736E0-3C3D-11CF-810C-00AA00389B71"); // IAccessible
    object found;
    Marshal.ThrowExceptionForHR(AccessibleObjectFromWindow(list, -4, ref type, out found)); // OBJID_CLIENT
    var state = found.GetType().InvokeMember("accState", System.Reflection.BindingFlags.GetProperty, null, found, new object[] { number });
    return (Convert.ToInt32(state) & 0x10) != 0; // STATE_SYSTEM_CHECKED
  }
  public static string Text(IntPtr w) { var s = new StringBuilder(4096); SendMessage(w, 0x000D, (IntPtr)4096, s); return s.ToString(); }
  static List<IntPtr> Visible(Action<Callback> list, string name) {
    var found = new List<IntPtr>();
    list((w, d) => { if (IsWindowVisible(w) && Class(w) == name) found.Add(w); return true; });
    return found;
  }
  public static IntPtr[] Top(string name) { return Visible(c => EnumWindows(c, IntPtr.Zero), name).ToArray(); }
  public static IntPtr[] Children(IntPtr parent, string name) { return Visible(c => EnumChildWindows(parent, c, IntPtr.Zero), name).ToArray(); }
}
'@
[void][Win]::SetProcessDPIAware()
New-Item -ItemType Directory -Force $Pictures | Out-Null
$app = "$env:ProgramFiles\Albion Lens"

function Assert($condition, $message) { if (-not $condition) { throw "FAIL: $message" } }
function Get-Rect($window) { $rect = New-Object Win+Rect; [void][Win]::GetWindowRect($window, [ref]$rect); $rect }
function Save-Picture($window, $name) {
  [void][Win]::SetForegroundWindow($window)
  Start-Sleep -Milliseconds 500
  $rect = Get-Rect $window
  $image = New-Object Drawing.Bitmap ($rect.Right - $rect.Left), ($rect.Bottom - $rect.Top)
  $graphics = [Drawing.Graphics]::FromImage($image)
  $graphics.CopyFromScreen($rect.Left, $rect.Top, 0, 0, $image.Size)
  $image.Save((Join-Path $Pictures "$name.png"))
  $graphics.Dispose(); $image.Dispose()
}
function Find-Button($wizard, $pattern) {
  [Win]::Children($wizard, 'TNewButton') |
    Where-Object { [Win]::Text($_) -match $pattern -and [Win]::IsWindowEnabled($_) } | Select-Object -First 1
}
# Goes to the last page and returns the window. Finish stays unpressed, since it
# would open the browser or the program.
function Open-LastPage($name, $language) {
  Start-Process $Setup -ArgumentList "/LANG=$language", '/NORESTART'
  $page = 0
  for ($i = 0; $i -lt 240; $i++) {
    Start-Sleep -Milliseconds 500
    $wizard = [Win]::Top('TWizardForm') | Select-Object -First 1
    if (-not $wizard) { continue }
    if (Find-Button $wizard '^(&Finish|&Concluir)$') { Save-Picture $wizard "$name-last"; return $wizard }
    $next = Find-Button $wizard '^(&Next|&Install|&Avançar|&Instalar)'
    if ($next) {
      $page++
      Save-Picture $wizard "$name-$page"
      [void][Win]::PostMessage($next, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) # BM_CLICK
    }
  }
  throw "FAIL: ${name}: the last page did not appear"
}
function Close-Setup {
  Get-Process | Where-Object { $_.Path -and ($_.Path -eq $Setup -or $_.Path -like '*\is-*.tmp\*.tmp') } | Stop-Process -Force
  Start-Sleep 1
}
function Assert-LastPage($name, $wizard, $language) {
  $labels = [Win]::Children($wizard, 'TNewStaticText')
  $lists = @([Win]::Children($wizard, 'TNewCheckListBox'))
  Assert ($lists.Count -eq 1) "${name}: want one list of options, got $($lists.Count)"
  $want = @{ en = 'Launch Albion Lens'; ptbr = 'Iniciar o Albion Lens' }[$language]
  $items = [Win]::Items($lists[0])
  Assert (($items -join '|') -ceq $want) "${name}: want the option '$want', got '$($items -join '|')'"
  Assert ([Win]::Checked($lists[0], 1)) "${name}: the option '$want' is not checked"
  $list = Get-Rect $lists[0]
  foreach ($one in $labels) {
    $rect = Get-Rect $one
    Assert ($rect.Bottom -le $list.Top) "${name}: the options cover the text: $([Win]::Text($one))"
  }
  $page = Get-Rect $wizard
  Assert ($list.Bottom -le $page.Bottom -and $list.Bottom -gt $list.Top) "${name}: the options do not fit the page"
  "ok ($name)"
}

Assert (-not (Test-Path $app)) 'Albion Lens is already installed'
$Setup = (Resolve-Path $Setup).Path
try {
  foreach ($language in 'en', 'ptbr') {
    $wizard = Open-LastPage $language $language
    Assert-LastPage "last page, $language" $wizard $language
    Close-Setup
  }
} catch {
  $screen = [Win]::Top('TWizardForm') | Select-Object -First 1
  if ($screen) { Save-Picture $screen 'failure' }
  throw
} finally {
  # A step that fails must not stop the next ones, nor hide the first error.
  try { Close-Setup } catch { "cleanup: $_" }
  try {
    if (Test-Path "$app\unins000.exe") { Start-Process "$app\unins000.exe" '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART' -Wait }
  } catch { "cleanup: $_" }
  # The uninstaller continues in a copy of itself, so wait for the folder to go.
  for ($i = 0; $i -lt 60 -and (Test-Path $app); $i++) { Start-Sleep -Milliseconds 500 }
}
Assert (-not (Test-Path $app)) "$app is still there after uninstalling"
