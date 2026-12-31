# End-to-end Windows verification for MSI (fresh per-user, per-machine, in-place
# takeover from 0.8.4 default/custom & 0.9.1-rc.1, rollback on post-copy failure,
# disk write failure, user cancel, running app, and post-MSI legacy EXE observation)
# plus Windows Portable ZIP (side-by-side data, move across folders, DPAPI unreadable
# blob preservation, read-only location error without fallback).
#
# Never run on a developer workstation; requires a disposable GitHub-hosted runner.
param(
    [string]$CandidateMSI = '',
    [string]$CandidatePortableZip = '',
    [string]$Previous084Exe = 'previous/actaviva-setup-0.8.4-amd64.exe',
    [string]$PreviousRC1Exe = 'previous/actaviva-setup-0.9.1-amd64.exe'
)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:UPGRADE_RUNNER -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'A disposable GitHub-hosted Windows runner is required'
}

$oldId = 'dev.actaviva.app'
$newId = 'moe.kiwi.actaviva'
$hkcuBase = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
$hklmBase = 'HKLM:\Software\Microsoft\Windows\CurrentVersion'
$extensions = 'm4a mp3 wav aac flac ogg opus amr caf aiff mp4 mov m4v mkv webm'.Split(' ')
$userPrograms = [Environment]::GetFolderPath('Programs')
$commonPrograms = [Environment]::GetFolderPath('CommonPrograms')
$desktop = [Environment]::GetFolderPath('DesktopDirectory')
$defaultUserDir = Join-Path $env:LOCALAPPDATA 'Programs\ActaViva'
$defaultMachineDir = Join-Path $env:ProgramFiles 'ActaViva'
$root = Join-Path $env:RUNNER_TEMP ('actaviva-win-e2e-' + [Guid]::NewGuid().ToString('N'))
$logs = (New-Item -Path 'windows-e2e-logs' -ItemType Directory -Force).FullName
$shell = New-Object -ComObject WScript.Shell
$env:MYGO_LOCALE = 'en'

if (-not $CandidateMSI) {
    $found = @(Get-ChildItem candidate-msi -Recurse -File -Filter 'ActaViva-*-windows-x64.msi')
    if ($found.Count -ne 1) { throw "Expected 1 x64 MSI, found $($found.Count)" }
    $CandidateMSI = $found[0].FullName
}
if (-not $CandidatePortableZip) {
    $found = @(Get-ChildItem candidate-windows -Recurse -File -Filter 'ActaViva-*-windows-x64-portable.zip')
    if ($found.Count -ne 1) { throw "Expected 1 x64 portable zip, found $($found.Count)" }
    $CandidatePortableZip = $found[0].FullName
}
$Previous084Exe = (Resolve-Path $Previous084Exe).Path
$PreviousRC1Exe = (Resolve-Path $PreviousRC1Exe).Path

$script:CurrentStep = 'init'
$script:LastMsiLog = ''
$otherAppName = 'ActaVivaTestOtherApp'
$otherAppCmd = '"C:\Program Files\OtherApp\other.exe" --background'
$otherAppFlag = [byte[]](2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)

function Write-Step([string]$msg) {
    $script:CurrentStep = $msg
    Write-Host "[win-e2e] $msg"
    Add-Content -LiteralPath "$logs\summary.log" -Value $msg
}
function Assert-True([bool]$ok, [string]$what) {
    if (-not $ok) { Write-Step "FAIL: $what"; throw $what }
}
function Assert-OtherStartupUntouched([string]$context) {
    Assert-True ((Read-Reg "$hkcuBase\Run" $otherAppName) -eq $otherAppCmd) "Unrelated startup Run entry altered ($context)"
    Assert-True (((Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $otherAppName) -join ',') -eq ($otherAppFlag -join ',')) "Unrelated StartupApproved entry altered ($context)"
}
function Read-Reg($path, $name) {
    $k = Get-Item -LiteralPath $path -ErrorAction SilentlyContinue
    if ($k) { return $k.GetValue($name) }
    return $null
}
function Get-UninstallEntries($hiveBase) {
    Get-ChildItem -LiteralPath "$hiveBase\Uninstall" -ErrorAction SilentlyContinue | Where-Object {
        $_.PSChildName -in @($oldId, $newId) -or $_.GetValue('DisplayName') -eq 'ActaViva'
    }
}
function Invoke-Proc($file, $arguments, $step, [int[]]$expected = @(0)) {
    Write-Step "$step : $file $arguments"
    $info = [Diagnostics.ProcessStartInfo]::new($file, $arguments)
    $info.UseShellExecute = $false
    $p = [Diagnostics.Process]::Start($info)
    try {
        if (-not $p.WaitForExit(120000)) { $p.Kill($true); throw "$step timed out" }
        Write-Step "  exit=$($p.ExitCode) expected=$($expected -join ',')"
        Assert-True ($p.ExitCode -in $expected) "$step exited $($p.ExitCode)"
        return $p.ExitCode
    } finally { $p.Dispose() }
}
function Invoke-Msi([string]$action, [string]$msi, [string]$extra, [string]$step, [int[]]$expected = @(0)) {
    $logFile = Join-Path $logs (($step -replace '[^a-zA-Z0-9_-]', '_') + '.msi.log')
    $script:LastMsiLog = $logFile
    $args = "$action `"$msi`" $extra /qn /norestart /l*v `"$logFile`""
    return Invoke-Proc 'msiexec.exe' $args $step $expected
}
function Open-And-Close-GUI([string]$exe, [string]$homeDir, [string]$vpDir, [string]$roamingAppData, [bool]$expectRender, [string]$expectStatePath) {
    if (Test-Path -LiteralPath "$homeDir\.pipeline.lock") { Remove-Item -LiteralPath "$homeDir\.pipeline.lock" -Force }
    $info = [Diagnostics.ProcessStartInfo]::new($exe)
    $info.UseShellExecute = $false
    if ($homeDir) { $info.Environment['ACTAVIVA_HOME'] = $homeDir } else { $info.Environment.Remove('ACTAVIVA_HOME') | Out-Null }
    if ($vpDir) { $info.Environment['ACTAVIVA_VOICEPRINTS'] = $vpDir } else { $info.Environment.Remove('ACTAVIVA_VOICEPRINTS') | Out-Null }
    if ($roamingAppData) { $info.Environment['APPDATA'] = $roamingAppData }
    $app = [Diagnostics.Process]::Start($info)
    try {
        $deadline = [DateTime]::UtcNow.AddSeconds(60)
        $lockPath = if ($homeDir) { "$homeDir\.pipeline.lock" } else { Join-Path (Split-Path $exe -Parent) 'data\library\.pipeline.lock' }
        do {
            Start-Sleep -Milliseconds 200
            $app.Refresh()
            if ($app.HasExited) { throw "Premature GUI exit $($app.ExitCode) for $exe" }
            if ([DateTime]::UtcNow -gt $deadline) { throw "GUI or queue did not start for $exe" }
        } until ($app.MainWindowHandle -ne [IntPtr]::Zero -and (Test-Path -LiteralPath $lockPath))

        if ($expectRender) {
            $logPath = if ($homeDir) { "$roamingAppData\ActaViva\logs\actaviva.log" } else { Join-Path (Split-Path $exe -Parent) 'data\logs\actaviva.log' }
            $pattern = "window: page rendered pid=$($app.Id)$"
            while (-not ((Test-Path -LiteralPath $logPath) -and (Select-String -LiteralPath $logPath -Pattern $pattern -Quiet))) {
                if ($app.HasExited -or [DateTime]::UtcNow -gt $deadline) { throw "No rendered page in $logPath" }
                Start-Sleep -Milliseconds 200
            }
        }
        Start-Sleep -Seconds 1
        Assert-True ($app.CloseMainWindow() -and $app.WaitForExit(30000)) "Window did not close for $exe"
        Assert-True ($app.ExitCode -eq 0) "GUI exit code $($app.ExitCode) for $exe"
    } finally {
        if (-not $app.HasExited) { $app.Kill($true) }
        $app.Dispose()
    }
    if ($expectStatePath) {
        Assert-True (Test-Path -LiteralPath $expectStatePath) "Missing window state at $expectStatePath"
    }
}

# Compile a tiny C# helper using P/Invoke MsiSetExternalUI to cancel MSI mid-InstallFiles.
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class MsiCancelHelper {
    public delegate int InstallUIHandler(IntPtr context, uint messageType, [MarshalAs(UnmanagedType.LPWStr)] string message);
    [DllImport("msi.dll", CharSet = CharSet.Unicode)]
    public static extern uint MsiSetInternalUI(uint dwUILevel, ref IntPtr phWnd);
    [DllImport("msi.dll", CharSet = CharSet.Unicode)]
    public static extern InstallUIHandler MsiSetExternalUI(InstallUIHandler puiHandler, uint dwMessageFilter, IntPtr pvContext);
    [DllImport("msi.dll", CharSet = CharSet.Unicode)]
    public static extern uint MsiInstallProduct(string szPackagePath, string szCommandLine);
    public static uint InstallAndCancelOnCopy(string msiPath, string cmdLine) {
        IntPtr hwnd = IntPtr.Zero;
        MsiSetInternalUI(2, ref hwnd); // INSTALLUILEVEL_NONE
        bool sawInstallFiles = false;
        InstallUIHandler handler = (ctx, msgType, msg) => {
            uint type = msgType & 0xFF000000;
            if (msg != null && msg.IndexOf("InstallFiles", StringComparison.OrdinalIgnoreCase) >= 0) {
                sawInstallFiles = true;
            }
            if (sawInstallFiles && type == 0x0A000000) { // INSTALLMESSAGE_PROGRESS
                return 2; // IDCANCEL
            }
            return 1; // IDOK
        };
        var prev = MsiSetExternalUI(handler, 0x0A000000 | 0x08000000, IntPtr.Zero);
        try {
            return MsiInstallProduct(msiPath, cmdLine);
        } finally {
            MsiSetExternalUI(prev, 0, IntPtr.Zero);
            GC.KeepAlive(handler);
        }
    }
}
"@

New-Item -ItemType Directory -Path $root -Force | Out-Null

# Seed an unrelated third-party startup entry to verify MSI uninstall only
# removes ActaViva's own Run / StartupApproved values and never touches others.
foreach ($p in "$hkcuBase\Run", "$hkcuBase\Explorer\StartupApproved\Run") {
    if (-not (Test-Path $p)) { New-Item $p -Force | Out-Null }
}
New-ItemProperty "$hkcuBase\Run" -Name $otherAppName -PropertyType String -Value $otherAppCmd -Force | Out-Null
New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $otherAppName -PropertyType Binary -Value $otherAppFlag -Force | Out-Null

try {
# ============================================================================
# 1. PORTABLE ZIP END-TO-END
# ============================================================================
Write-Step '=== 1. Windows Portable ZIP E2E ==='
$portA = Join-Path $root 'portable-a'
$portB = Join-Path $root 'portable-b'
$cleanAppData = Join-Path $root 'portable-host-appdata'
$cleanLocal = Join-Path $root 'portable-host-local'
New-Item -ItemType Directory -Path $portA, $cleanAppData, $cleanLocal -Force | Out-Null
Expand-Archive -LiteralPath $CandidatePortableZip -DestinationPath $portA -Force
$appA = Join-Path $portA 'ActaViva'
foreach ($f in 'ActaViva.exe', 'Sqlitecore.dll', 'tinyasr.dll', 'icon.png', 'licenses.txt', 'ActaViva.portable') {
    Assert-True (Test-Path -LiteralPath (Join-Path $appA $f)) "Portable zip missing $f"
}
foreach ($bad in 'Uninstall.exe', '.mygo-files', '.msi-managed') {
    Assert-True (-not (Test-Path -LiteralPath (Join-Path $appA $bad))) "Portable zip must not contain $bad"
}

# Launch portable GUI with clean APPDATA/LOCALAPPDATA and NO ACTAVIVA_HOME override.
$origLocal = $env:LOCALAPPDATA
try {
    $env:LOCALAPPDATA = $cleanLocal
    Open-And-Close-GUI (Join-Path $appA 'ActaViva.exe') '' '' $cleanAppData $true (Join-Path $appA 'data\state\window-state.json')
} finally { $env:LOCALAPPDATA = $origLocal }

Assert-True (Test-Path -LiteralPath (Join-Path $appA 'data\library\actaviva.db')) 'Portable DB not beside exe'
Assert-True (Test-Path -LiteralPath (Join-Path $appA 'data\webview2')) 'Portable WebView2 data not beside exe'
Assert-True (Test-Path -LiteralPath (Join-Path $appA 'data\logs\actaviva.log')) 'Portable logs not beside exe'
Assert-True (-not (Test-Path -LiteralPath (Join-Path $cleanAppData 'ActaViva'))) 'Portable wrote to host APPDATA'
Assert-True (-not (Test-Path -LiteralPath (Join-Path $cleanLocal 'ActaViva\WebView2'))) 'Portable wrote to host LOCALAPPDATA WebView2'

# Seed a library probe & another machine's DPAPI slot file, move entire folder A -> B.
$portProbe = Join-Path $appA 'data\library\portable.probe'
[IO.File]::WriteAllText($portProbe, 'portable-ok')
$otherSecretsDir = Join-Path $appA 'data\library\secrets'
New-Item -ItemType Directory -Path $otherSecretsDir -Force | Out-Null
$otherSlotFile = Join-Path $otherSecretsDir '000011112222333344445555.dpapi'
$fakeDpapi = [Text.Encoding]::ASCII.GetBytes('unreadable-from-other-pc')
[IO.File]::WriteAllBytes($otherSlotFile, $fakeDpapi)
Move-Item -LiteralPath $appA -Destination $portB
Open-And-Close-GUI (Join-Path $portB 'ActaViva.exe') '' '' $cleanAppData $true (Join-Path $portB 'data\state\window-state.json')
Assert-True ((Get-Content -LiteralPath (Join-Path $portB 'data\library\portable.probe') -Raw) -eq 'portable-ok') 'Portable probe lost after move'
$afterDpapi = [IO.File]::ReadAllBytes((Join-Path $portB 'data\library\secrets\000011112222333344445555.dpapi'))
Assert-True (([Convert]::ToBase64String($afterDpapi)) -eq ([Convert]::ToBase64String($fakeDpapi))) 'Other machine DPAPI slot file was altered or deleted'
$slotFiles = @(Get-ChildItem -LiteralPath (Join-Path $portB 'data\library\secrets') -Filter '*.dpapi' -File)
Assert-True ($slotFiles.Count -ge 2) "Expected own machine DPAPI slot file alongside other machine file, found $($slotFiles.Count)"

# Read-only portable location: must fail cleanly without falling back to APPDATA.
$roDir = Join-Path $root 'portable-readonly'
Copy-Item -LiteralPath $portB -Destination $roDir -Recurse -Force
Remove-Item -LiteralPath (Join-Path $roDir 'data') -Recurse -Force
$acl = Get-Acl -LiteralPath $roDir
$denyRule = New-Object Security.AccessControl.FileSystemAccessRule([Security.Principal.WindowsIdentity]::GetCurrent().Name, 'Write', 'ContainerInherit,ObjectInherit', 'None', 'Deny')
$acl.AddAccessRule($denyRule)
Set-Acl -LiteralPath $roDir -AclObject $acl
try {
    $roInfo = [Diagnostics.ProcessStartInfo]::new((Join-Path $roDir 'ActaViva.exe'), 'list')
    $roInfo.UseShellExecute = $false
    $roInfo.RedirectStandardError = $true
    $roInfo.Environment['APPDATA'] = $cleanAppData
    $roProc = [Diagnostics.Process]::Start($roInfo)
    $roErr = $roProc.StandardError.ReadToEnd()
    $roProc.WaitForExit(30000) | Out-Null
    Write-Step "Read-only portable exit=$($roProc.ExitCode) stderr=$($roErr.Trim())"
    Assert-True ($roProc.ExitCode -ne 0) 'Read-only portable must exit non-zero'
    Assert-True (-not (Test-Path -LiteralPath (Join-Path $cleanAppData 'ActaViva'))) 'Read-only portable silently fell back to APPDATA'
} finally {
    $acl.RemoveAccessRule($denyRule) | Out-Null
    Set-Acl -LiteralPath $roDir -AclObject $acl
}
Write-Step 'PASS: Windows Portable ZIP E2E'

# ============================================================================
# 2. FRESH PER-USER & PER-MACHINE MSI
# ============================================================================
Write-Step '=== 2. Fresh Per-User & Per-Machine MSI ==='
Invoke-Msi '/i' $CandidateMSI '' 'Fresh_PerUser_Install'
Assert-True (Test-Path -LiteralPath (Join-Path $defaultUserDir 'ActaViva.exe')) 'Per-user MSI exe missing'
Assert-True (Test-Path -LiteralPath (Join-Path $defaultUserDir '.msi-managed')) 'Per-user MSI marker missing'
Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 1) 'Per-user MSI uninstall entry count != 1'
Assert-True (Test-Path -LiteralPath (Join-Path $userPrograms 'ActaViva.lnk')) 'Per-user Start Menu shortcut missing'
$freshHome = Join-Path $root 'fresh-msi-home'
$freshVP = Join-Path $root 'fresh-msi-vp'
$freshCfg = Join-Path $root 'fresh-msi-cfg'
New-Item -ItemType Directory -Path $freshHome, $freshVP, $freshCfg -Force | Out-Null
[IO.File]::WriteAllText("$freshHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
Open-And-Close-GUI (Join-Path $defaultUserDir 'ActaViva.exe') $freshHome $freshVP $freshCfg $true "$freshCfg\$newId\window-state.json"
Invoke-Msi '/x' $CandidateMSI '' 'Fresh_PerUser_Uninstall'
Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultUserDir 'ActaViva.exe'))) 'Per-user MSI exe remained after uninstall'
Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 0) 'Per-user MSI uninstall entry remained'
Assert-True (Test-Path -LiteralPath "$freshHome\settings.json") 'Uninstall deleted library'

Invoke-Msi '/i' $CandidateMSI 'ALLUSERS=1' 'Fresh_PerMachine_Install'
Assert-True (Test-Path -LiteralPath (Join-Path $defaultMachineDir 'ActaViva.exe')) 'Per-machine MSI exe missing'
Assert-True (Test-Path -LiteralPath (Join-Path $defaultMachineDir '.msi-managed')) 'Per-machine MSI marker missing'
Assert-True (Test-Path -LiteralPath (Join-Path $commonPrograms 'ActaViva.lnk')) 'Per-machine Common Start Menu shortcut missing'
Assert-True ((Read-Reg 'HKLM:\Software\Classes\actaviva\shell\open\command' '') -eq "`"$defaultMachineDir\ActaViva.exe`" `"%1`"") 'Per-machine URL handler missing'
Invoke-Msi '/x' $CandidateMSI 'ALLUSERS=1' 'Fresh_PerMachine_Uninstall'
Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultMachineDir 'ActaViva.exe'))) 'Per-machine MSI exe remained after uninstall'
Write-Step 'PASS: Fresh Per-User & Per-Machine MSI'

# ============================================================================
# 3. IN-PLACE TAKEOVER FROM 0.8.4 (DEFAULT & CUSTOM DIR, LOGIN ENABLED/DISABLED)
# ============================================================================
Write-Step '=== 3. In-Place Takeover from 0.8.4 (default + custom) ==='
foreach ($loc in 'default', 'custom') {
    $loginMode = if ($loc -eq 'default') { 'enabled' } else { 'disabled' }
    $fx = Join-Path $root "takeover-084-$loc"
    $homeDir = "$fx\library"; $vpDir = "$fx\voices"; $cfgDir = "$fx\config"
    $dir = if ($loc -eq 'custom') { "$fx\Studio App" } else { $defaultUserDir }
    $exe = "$dir\ActaViva.exe"
    $loginCmd = "`"$exe`" --mygo-opened-at-login"
    New-Item -ItemType Directory -Path $homeDir, $vpDir, $cfgDir -Force | Out-Null
    $probe = "$homeDir\library.probe"
    [IO.File]::WriteAllBytes($probe, [Security.Cryptography.RandomNumberGenerator]::GetBytes(128))
    $probeHash = (Get-FileHash $probe).Hash
    [IO.File]::WriteAllText("$homeDir\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')

    $opt = if ($loc -eq 'custom') { "/S /D=$dir" } else { '/S' }
    Invoke-Proc $Previous084Exe $opt "Install_084_$loc"
    $sc = $shell.CreateShortcut("$desktop\ActaViva.lnk"); $sc.TargetPath = $exe; $sc.Save()
    $userKeepFile = "$dir\user-keep.txt"
    $userKeepSub = "$dir\user-sub\keep.txt"
    if ($loc -eq 'custom') {
        New-Item -ItemType Directory -Path "$dir\user-sub" -Force | Out-Null
        [IO.File]::WriteAllText($userKeepFile, 'keep-root-file')
        [IO.File]::WriteAllText($userKeepSub, 'keep-sub-file')
        $userKeepHash = (Get-FileHash $userKeepFile).Hash
        $userKeepSubHash = (Get-FileHash $userKeepSub).Hash
    }
    $oldExeHash = (Get-FileHash $exe).Hash
    $oldSqliteHash = (Get-FileHash "$dir\Sqlitecore.dll").Hash
    Open-And-Close-GUI $exe $homeDir $vpDir $cfgDir $false "$cfgDir\$oldId\window-state.json"

    $stateFile = "$cfgDir\$oldId\window-state.json"
    $st = Get-Content $stateFile -Raw | ConvertFrom-Json -AsHashtable
    $st['upgradeProbe'] = $st.main
    $st | ConvertTo-Json -Depth 5 | Set-Content $stateFile -Encoding utf8NoBOM

    $flag = [byte[]]::new(12); $flag[0] = if ($loginMode -eq 'enabled') { 2 } else { 3 }
    foreach ($p in "$hkcuBase\Run", "$hkcuBase\Explorer\StartupApproved\Run") {
        if (-not (Test-Path $p)) { New-Item $p -Force | Out-Null }
    }
    New-ItemProperty "$hkcuBase\Run" -Name $oldId -PropertyType String -Value $loginCmd -Force | Out-Null
    New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $oldId -PropertyType Binary -Value $flag -Force | Out-Null

    # Per-machine MSI must refuse while current user has legacy per-user EXE.
    Invoke-Msi '/i' $CandidateMSI 'ALLUSERS=1' "Block_PerMachine_Over_084_$loc" @(1603)
    Assert-True ((Get-FileHash $exe).Hash -eq $oldExeHash) 'Blocked per-machine MSI modified old EXE'

    # Per-user MSI takes over in place.
    Invoke-Msi '/i' $CandidateMSI '' "Takeover_084_$loc"
    Assert-True ((Get-FileHash $exe).Hash -ne $oldExeHash) "ActaViva.exe not overwritten ($loc)"
    Assert-True ((Get-FileHash "$dir\Sqlitecore.dll").Hash -ne $oldSqliteHash -or (Test-Path "$dir\tinyasr.dll")) "DLLs not updated ($loc)"
    Assert-True (Test-Path -LiteralPath "$dir\.msi-managed") "MSI marker missing ($loc)"
    Assert-True (-not (Test-Path -LiteralPath "$dir\Uninstall.exe")) "Legacy Uninstall.exe remained ($loc)"
    Assert-True (-not (Test-Path -LiteralPath "$dir\.mygo-files")) "Legacy .mygo-files remained ($loc)"
    if ($loc -eq 'custom') {
        Assert-True ((Test-Path -LiteralPath $userKeepFile) -and (Get-FileHash $userKeepFile).Hash -eq $userKeepHash) 'Custom dir user file deleted during takeover'
        Assert-True ((Test-Path -LiteralPath $userKeepSub) -and (Get-FileHash $userKeepSub).Hash -eq $userKeepSubHash) 'Custom dir user subfolder file deleted during takeover'
    }
    Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 1) "Expected 1 Uninstall entry after takeover ($loc)"
    Assert-True (-not (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId")) "Old Uninstall key remained ($loc)"
    $smLinks = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
    Assert-True ($smLinks.Count -eq 1 -and $shell.CreateShortcut($smLinks[0].FullName).TargetPath -eq $exe) "Start Menu shortcut mismatch ($loc)"
    foreach ($ext in $extensions) {
        Assert-True ($null -ne (Read-Reg "HKCU:\Software\Classes\.$ext\OpenWithProgids" "$newId.$ext")) "Missing new OpenWith $ext"
        Assert-True ($null -eq (Read-Reg "HKCU:\Software\Classes\.$ext\OpenWithProgids" "$oldId.$ext")) "Duplicate old OpenWith $ext"
    }

    Open-And-Close-GUI $exe $homeDir $vpDir $cfgDir $true "$cfgDir\$newId\window-state.json"
    Assert-True (-not (Test-Path -LiteralPath $stateFile)) 'Old window-state.json not migrated'
    $after = Get-Content "$cfgDir\$newId\window-state.json" -Raw | ConvertFrom-Json
    Assert-True ($after.upgradeProbe.width -eq $st.main.width) 'Migrated window state lost'
    Assert-True ((Read-Reg "$hkcuBase\Run" $newId) -eq $loginCmd) "Login command not migrated ($loc)"
    Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $oldId)) "Old login Run value remained ($loc)"
    Assert-True (((Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId) -join ',') -eq ($flag -join ',')) "Login approval state changed ($loc)"
    Assert-True ((Get-FileHash $probe).Hash -eq $probeHash) "Library probe changed ($loc)"

    Invoke-Msi '/x' $CandidateMSI '' "Uninstall_After_084_$loc"
    Assert-True (-not (Test-Path -LiteralPath $exe)) "Exe remained after MSI uninstall ($loc)"
    Assert-True (-not (Test-Path -LiteralPath "$desktop\ActaViva.lnk")) "Desktop shortcut remained after MSI uninstall ($loc)"
    if ($loc -eq 'custom') {
        Assert-True ((Test-Path -LiteralPath $userKeepFile) -and (Get-FileHash $userKeepFile).Hash -eq $userKeepHash) 'Custom dir user file deleted during MSI uninstall'
        Assert-True ((Test-Path -LiteralPath $userKeepSub) -and (Get-FileHash $userKeepSub).Hash -eq $userKeepSubHash) 'Custom dir user subfolder file deleted during MSI uninstall'
    }
    Assert-True ((Get-FileHash $probe).Hash -eq $probeHash) "Library changed on uninstall ($loc)"
    Assert-True (Test-Path -LiteralPath "$cfgDir\$newId\window-state.json") "Window state deleted on uninstall ($loc)"
    Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $newId)) "Login Run value remained after MSI uninstall ($loc)"
    Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId)) "Login StartupApproved value remained after MSI uninstall ($loc)"
    Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $oldId)) "Legacy login Run value remained after MSI uninstall ($loc)"
    Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $oldId)) "Legacy login StartupApproved value remained after MSI uninstall ($loc)"
    Assert-OtherStartupUntouched "after 0.8.4 takeover uninstall ($loc)"
}
Write-Step 'PASS: In-Place Takeover from 0.8.4 (default + custom)'

# ============================================================================
# 4. IN-PLACE TAKEOVER FROM v0.9.1-rc.1 (SAME VERSION EXE + UNVERSIONED DLL)
# ============================================================================
Write-Step '=== 4. In-Place Takeover from v0.9.1-rc.1 ==='
$rcFx = Join-Path $root 'takeover-rc1'
$rcHome = "$rcFx\library"; $rcVP = "$rcFx\voices"; $rcCfg = "$rcFx\config"
New-Item -ItemType Directory -Path $rcHome, $rcVP, $rcCfg -Force | Out-Null
[IO.File]::WriteAllText("$rcHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
Invoke-Proc $PreviousRC1Exe '/S' 'Install_091_rc1'
$rcExe = "$defaultUserDir\ActaViva.exe"
$rcExeHash = (Get-FileHash $rcExe).Hash
# Mutate unversioned DLLs in place to prove REINSTALLMODE=amus forcibly replaces unversioned DLLs!
[IO.File]::WriteAllBytes("$defaultUserDir\Sqlitecore.dll", [Text.Encoding]::ASCII.GetBytes('stale-unversioned-dll'))
$staleDllHash = (Get-FileHash "$defaultUserDir\Sqlitecore.dll").Hash
Invoke-Msi '/i' $CandidateMSI '' 'Takeover_091_rc1'
Assert-True ((Get-FileHash $rcExe).Hash -ne $rcExeHash) 'Same-version ActaViva.exe was NOT replaced'
Assert-True ((Get-FileHash "$defaultUserDir\Sqlitecore.dll").Hash -ne $staleDllHash) 'Unversioned Sqlitecore.dll was NOT replaced'
Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe")) 'rc.1 Uninstall.exe remained'
Assert-True (-not (Test-Path -LiteralPath "$hkcuBase\Uninstall\$newId")) 'rc.1 NSIS Uninstall key remained'
Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 1) 'Expected 1 Uninstall entry after rc.1 takeover'
Open-And-Close-GUI $rcExe $rcHome $rcVP $rcCfg $true "$rcCfg\$newId\window-state.json"
Invoke-Msi '/x' $CandidateMSI '' 'Uninstall_After_rc1'
Write-Step 'PASS: In-Place Takeover from v0.9.1-rc.1'

# ============================================================================
# 4b. SAME-VERSION (0.9.1), DIFFERENT-PRODUCTCODE MSI UPGRADE
# ============================================================================
Write-Step '=== 4b. Same-Version, Different-ProductCode MSI Upgrade ==='
function New-ClonedProductCodeMSI([string]$srcMsi, [string]$dstMsi) {
    Copy-Item -LiteralPath $srcMsi -Destination $dstMsi -Force
    $installer = New-Object -ComObject WindowsInstaller.Installer
    $db = $installer.GetType().InvokeMember('OpenDatabase', 'InvokeMethod', $null, $installer, @($dstMsi, 1))
    $newCode = ('{' + [Guid]::NewGuid().ToString().ToUpper() + '}')
    $newPkg = ('{' + [Guid]::NewGuid().ToString().ToUpper() + '}')
    $view = $db.GetType().InvokeMember('OpenView', 'InvokeMethod', $null, $db, @("UPDATE ``Property`` SET ``Value``='$newCode' WHERE ``Property``='ProductCode'"))
    $view.GetType().InvokeMember('Execute', 'InvokeMethod', $null, $view, $null) | Out-Null
    $view.GetType().InvokeMember('Close', 'InvokeMethod', $null, $view, $null) | Out-Null
    $sum = $db.GetType().InvokeMember('SummaryInformation', 'GetProperty', $null, $db, @(2))
    $sum.GetType().InvokeMember('Property', 'SetProperty', $null, $sum, @(9, $newPkg)) | Out-Null
    $sum.GetType().InvokeMember('Persist', 'InvokeMethod', $null, $sum, $null) | Out-Null
    $db.GetType().InvokeMember('Commit', 'InvokeMethod', $null, $db, $null) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($sum) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($view) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($db) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($installer) | Out-Null
    return $newCode
}
$secondMsi = Join-Path $root 'ActaViva-same-version-2.msi'
$secondProductCode = New-ClonedProductCodeMSI $CandidateMSI $secondMsi
Write-Step "Cloned same-version MSI with new ProductCode=$secondProductCode"

$sameCases = @(
    @{ Name = 'PerUser_Default'; InstallExtra = ''; UpgradeExtra = ''; Hive = $hkcuBase; ExpectedDir = $defaultUserDir; LoginEnabled = $true },
    @{ Name = 'PerUser_Custom';  InstallExtra = "INSTALLFOLDER=`"$root\Custom MSI Dir`""; UpgradeExtra = ''; Hive = $hkcuBase; ExpectedDir = "$root\Custom MSI Dir"; LoginEnabled = $false },
    @{ Name = 'PerMachine';      InstallExtra = 'ALLUSERS=1'; UpgradeExtra = 'ALLUSERS=1'; Hive = $hklmBase; ExpectedDir = $defaultMachineDir; LoginEnabled = $true }
)
foreach ($scCase in $sameCases) {
    $svHome = Join-Path $root ("sv-home-" + $scCase.Name)
    New-Item -ItemType Directory -Path $svHome -Force | Out-Null
    $svProbe = Join-Path $svHome 'library.probe'
    [IO.File]::WriteAllText($svProbe, 'same-version-probe-' + $scCase.Name)
    [IO.File]::WriteAllText((Join-Path $svHome 'settings.json'), '{"guide":"done","agent_net":"off","languages":true}')

    Invoke-Msi '/i' $CandidateMSI $scCase.InstallExtra ("SameVer_First_" + $scCase.Name)
    Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe')) "First same-version MSI missing in $($scCase.ExpectedDir)"
    $firstEntries = @(Get-UninstallEntries $scCase.Hive)
    Assert-True ($firstEntries.Count -eq 1) "Expected 1 uninstall entry after first MSI ($($scCase.Name))"
    $firstCode = $firstEntries[0].PSChildName

    # Seed app-managed Open-at-Login state (enabled or disabled) before same-version upgrade.
    $svLoginCmd = "`"$(Join-Path $scCase.ExpectedDir 'ActaViva.exe')`" --mygo-opened-at-login"
    $svFlag = [byte[]]::new(12); $svFlag[0] = if ($scCase.LoginEnabled) { 2 } else { 3 }
    New-ItemProperty "$hkcuBase\Run" -Name $newId -PropertyType String -Value $svLoginCmd -Force | Out-Null
    New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $newId -PropertyType Binary -Value $svFlag -Force | Out-Null

    # Upgrade with same version (0.9.1) and different ProductCode (note: no INSTALLFOLDER passed for custom dir!).
    Invoke-Msi '/i' $secondMsi $scCase.UpgradeExtra ("SameVer_Second_" + $scCase.Name)
    $afterEntries = @(Get-UninstallEntries $scCase.Hive)
    Assert-True ($afterEntries.Count -eq 1) "Expected 1 uninstall entry after same-version upgrade ($($scCase.Name)), found $($afterEntries.Count)"
    Assert-True ($afterEntries[0].PSChildName -eq $secondProductCode -and $afterEntries[0].PSChildName -ne $firstCode) "Expected ProductCode $secondProductCode after same-version upgrade ($($scCase.Name)), got $($afterEntries[0].PSChildName)"
    Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe')) "Expected install dir preserved ($($scCase.ExpectedDir))"
    Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir '.msi-managed')) "Expected .msi-managed in $($scCase.ExpectedDir)"
    Assert-True ((Get-Content -LiteralPath $svProbe -Raw) -eq ('same-version-probe-' + $scCase.Name)) "Library probe changed ($($scCase.Name))"
    Assert-True (Test-Path -LiteralPath (Join-Path $svHome 'settings.json')) "Settings missing ($($scCase.Name))"
    # Same-version upgrade must NOT trigger uninstall login cleanup; enabled/disabled state stays unchanged.
    Assert-True ((Read-Reg "$hkcuBase\Run" $newId) -eq $svLoginCmd) "Same-version upgrade altered login Run entry ($($scCase.Name))"
    Assert-True (((Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId) -join ',') -eq ($svFlag -join ',')) "Same-version upgrade altered login StartupApproved state ($($scCase.Name))"
    Assert-OtherStartupUntouched "after same-version upgrade ($($scCase.Name))"

    # True uninstall must remove ActaViva's login entries while keeping other apps untouched.
    Invoke-Msi '/x' $secondMsi $scCase.UpgradeExtra ("SameVer_Uninstall_" + $scCase.Name)
    Assert-True (@(Get-UninstallEntries $scCase.Hive).Count -eq 0) "Uninstall entry remained after same-version cleanup ($($scCase.Name))"
    Assert-True (-not (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe'))) "Exe remained after same-version cleanup ($($scCase.Name))"
    Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $newId)) "Login Run value remained after MSI uninstall ($($scCase.Name))"
    Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId)) "Login StartupApproved value remained after MSI uninstall ($($scCase.Name))"
    Assert-OtherStartupUntouched "after same-version uninstall ($($scCase.Name))"
}
Write-Step 'PASS: Same-Version, Different-ProductCode MSI Upgrade'

# ============================================================================
# 5. ROLLBACK SAFETY: POST-COPY FAILURE, DISK WRITE FAILURE, USER CANCEL
# ============================================================================
Write-Step '=== 5. Rollback Safety (post-copy failure, disk write failure, cancel) ==='
$rbFx = Join-Path $root 'rollback-084'
$rbHome = "$rbFx\library"; $rbVP = "$rbFx\voices"; $rbCfg = "$rbFx\config"
New-Item -ItemType Directory -Path $rbHome, $rbVP, $rbCfg -Force | Out-Null
[IO.File]::WriteAllText("$rbHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
Invoke-Proc $Previous084Exe '/S' 'Install_084_For_Rollback'
$rbExe = "$defaultUserDir\ActaViva.exe"
$rbOrigExeHash = (Get-FileHash $rbExe).Hash
$rbOrigUninstHash = (Get-FileHash "$defaultUserDir\Uninstall.exe").Hash

# 5a. Forced failure AFTER InstallFiles: deny write on Start Menu Programs so CreateShortcuts fails.
$smAcl = Get-Acl -LiteralPath $userPrograms
$smDeny = New-Object Security.AccessControl.FileSystemAccessRule([Security.Principal.WindowsIdentity]::GetCurrent().Name, 'CreateFiles,WriteData', 'None', 'None', 'Deny')
$smAcl.AddAccessRule($smDeny)
Set-Acl -LiteralPath $userPrograms -AclObject $smAcl
try {
    Invoke-Msi '/i' $CandidateMSI '' 'Rollback_PostCopy_CreateShortcuts_Failure' @(1603)
} finally {
    $smAcl.RemoveAccessRule($smDeny) | Out-Null
    Set-Acl -LiteralPath $userPrograms -AclObject $smAcl
}
Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'Post-copy rollback did not restore 0.8.4 ActaViva.exe'
Assert-True ((Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") -and ((Get-FileHash "$defaultUserDir\Uninstall.exe").Hash -eq $rbOrigUninstHash)) 'Post-copy rollback did not restore Uninstall.exe'
Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'Post-copy rollback did not restore 0.8.4 Uninstall key'
Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
Write-Step 'PASS: 5a Post-copy failure rollback'

# 5b. Disk write failure: deny write on ActaViva.exe so InstallFiles fails mid-copy.
$exeAcl = Get-Acl -LiteralPath $rbExe
$exeDeny = New-Object Security.AccessControl.FileSystemAccessRule([Security.Principal.WindowsIdentity]::GetCurrent().Name, 'Write,Delete', 'None', 'None', 'Deny')
$exeAcl.AddAccessRule($exeDeny)
Set-Acl -LiteralPath $rbExe -AclObject $exeAcl
try {
    Invoke-Msi '/i' $CandidateMSI '' 'Rollback_DiskWrite_Failure' @(1603)
} finally {
    $exeAcl.RemoveAccessRule($exeDeny) | Out-Null
    Set-Acl -LiteralPath $rbExe -AclObject $exeAcl
}
Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'Disk-write rollback did not preserve 0.8.4 ActaViva.exe'
Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'Disk-write rollback lost 0.8.4 Uninstall key'
Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
Write-Step 'PASS: 5b Disk write failure rollback'

# 5c. User cancel during InstallFiles via MsiSetExternalUI.
$cancelCode = [MsiCancelHelper]::InstallAndCancelOnCopy($CandidateMSI, 'REBOOT=ReallySuppress')
Write-Step "User cancel test exit=$cancelCode"
Assert-True ($cancelCode -eq 1602) "Expected 1602 ERROR_INSTALL_USEREXIT, got $cancelCode"
Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'User-cancel rollback did not restore 0.8.4 ActaViva.exe'
Assert-True (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") 'User-cancel rollback did not restore Uninstall.exe'
Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'User-cancel rollback did not restore 0.8.4 Uninstall key'
Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
Write-Step 'PASS: 5c User cancel rollback'

# ============================================================================
# 6. RUNNING APP DURING SILENT MSI INSTALL
# ============================================================================
Write-Step '=== 6. Running App During Silent MSI Install ==='
$runInfo = [Diagnostics.ProcessStartInfo]::new($rbExe)
$runInfo.UseShellExecute = $false
$runInfo.Environment['ACTAVIVA_HOME'] = $rbHome
$runInfo.Environment['ACTAVIVA_VOICEPRINTS'] = $rbVP
$runInfo.Environment['APPDATA'] = $rbCfg
$running = [Diagnostics.Process]::Start($runInfo)
try {
    $limit = [DateTime]::UtcNow.AddSeconds(45)
    do { Start-Sleep -Milliseconds 200; $running.Refresh() } until ($running.MainWindowHandle -ne [IntPtr]::Zero -or [DateTime]::UtcNow -gt $limit)
    Assert-True ($running.MainWindowHandle -ne [IntPtr]::Zero) 'Could not open 0.8.4 for running-app test'
    $runExit = Invoke-Msi '/i' $CandidateMSI '' 'Silent_Install_While_Running' @(0, 1603, 3010)
    Write-Step "Running-app silent install exit=$runExit appHasExited=$($running.HasExited)"
} finally {
    if (-not $running.HasExited) { $running.Kill($true) }
    $running.Dispose()
}

# Ensure clean MSI installed state before observation #7
if (-not (Test-Path -LiteralPath "$defaultUserDir\.msi-managed")) {
    Invoke-Msi '/i' $CandidateMSI '' 'Install_MSI_For_LegacyExe_Observation'
}

# ============================================================================
# 7. OBSERVATION: USER MISTAKENLY RUNS OLD 0.8.4 EXE AFTER MSI IS INSTALLED
# ============================================================================
Write-Step '=== 7. Observation: Legacy 0.8.4 EXE Run After MSI ==='
$msiHashBefore = (Get-FileHash "$defaultUserDir\ActaViva.exe").Hash
Invoke-Proc $Previous084Exe '/S' 'Observe_Legacy_084_Over_MSI'
$msiHashAfter = (Get-FileHash "$defaultUserDir\ActaViva.exe").Hash
$entriesAfter = @(Get-UninstallEntries $hkcuBase | ForEach-Object { $_.PSChildName })
Write-Step "Observed after running old 0.8.4 EXE over Per-User MSI: exeOverwritten=$($msiHashBefore -ne $msiHashAfter), uninstallEntries=$($entriesAfter -join ','), libraryIntact=$(Test-Path "$rbHome\settings.json")"

# Clean up observation state
if (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") {
    Invoke-Proc "$defaultUserDir\Uninstall.exe" '/S' 'Cleanup_Observed_084'
    Start-Sleep -Seconds 3
}
Invoke-Msi '/x' $CandidateMSI '' 'Cleanup_Observed_MSI' @(0, 1605)
Assert-OtherStartupUntouched 'at end of suite'
Write-Step 'ALL WINDOWS MSI AND PORTABLE TESTS COMPLETED'
} catch {
    $failLine = "[win-e2e] FAILED at step '$($script:CurrentStep)' (line $($_.InvocationInfo.ScriptLineNumber)): $($_.Exception.Message)"
    Write-Host $failLine
    Add-Content -LiteralPath "$logs\summary.log" -Value $failLine
    if ($script:LastMsiLog -and (Test-Path -LiteralPath $script:LastMsiLog)) {
        Write-Host "[win-e2e] Relevant lines from $($script:LastMsiLog):"
        $interesting = Select-String -LiteralPath $script:LastMsiLog -Pattern 'Return value 3|Error [0-9]+|WixQuietExec|CAQuietExec|LaunchConditions' | Select-Object -Last 30
        foreach ($m in $interesting) {
            Write-Host "  $($m.Line)"
            Add-Content -LiteralPath "$logs\summary.log" -Value "  [msi.log] $($m.Line)"
        }
    }
    throw
} finally {
    Remove-ItemProperty "$hkcuBase\Run" -Name $otherAppName -ErrorAction SilentlyContinue
    Remove-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $otherAppName -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $root -Recurse -Force -ErrorAction SilentlyContinue
}
