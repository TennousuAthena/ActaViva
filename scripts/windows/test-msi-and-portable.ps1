# End-to-end Windows verification for MSI (fresh per-user, per-machine, in-place
# takeover from 0.8.4 default/custom & 0.9.1-rc.1, same-version different-ProductCode
# upgrade, rollback on post-copy deferred failure / disk write failure / user cancel,
# running app graceful close without panic, post-MSI legacy EXE observation, and
# non-administrator standard-user per-user install & takeover) plus Windows Portable ZIP.
#
# Independent groups continue running if an earlier group fails, with full machine
# cleanup between groups, and exit non-zero at the end if any group failed.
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
$hkcuWowBase = 'HKCU:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'
$hklmWowBase = 'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'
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
$script:GroupResults = [Collections.Generic.List[hashtable]]::new()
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
function Read-Reg($path, $name) {
    $k = Get-Item -LiteralPath $path -ErrorAction SilentlyContinue
    if ($k) { return $k.GetValue($name) }
    return $null
}
function Assert-OtherStartupUntouched([string]$context) {
    Assert-True ((Read-Reg "$hkcuBase\Run" $otherAppName) -eq $otherAppCmd) "Unrelated startup Run entry altered ($context)"
    Assert-True (((Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $otherAppName) -join ',') -eq ($otherAppFlag -join ',')) "Unrelated StartupApproved entry altered ($context)"
}
function Get-UninstallEntries($hiveBase) {
    Get-ChildItem -LiteralPath "$hiveBase\Uninstall" -ErrorAction SilentlyContinue | Where-Object {
        $_.PSChildName -in @($oldId, $newId) -or $_.GetValue('DisplayName') -eq 'ActaViva'
    }
}
function Dump-AllUninstallEntries([string]$context) {
    $locations = @(
        @{ Label = 'HKCU64'; Base = $hkcuBase },
        @{ Label = 'HKCU32'; Base = $hkcuWowBase },
        @{ Label = 'HKLM64'; Base = $hklmBase },
        @{ Label = 'HKLM32'; Base = $hklmWowBase }
    )
    $lines = [Collections.Generic.List[string]]::new()
    foreach ($loc in $locations) {
        $entries = @(Get-UninstallEntries $loc.Base)
        foreach ($e in $entries) {
            $lines.Add("$($loc.Label)\$($e.PSChildName) DisplayName='$($e.GetValue('DisplayName'))' InstallLocation='$($e.GetValue('InstallLocation'))' UninstallString='$($e.GetValue('UninstallString'))'")
        }
    }
    $userDataRoot = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Installer\UserData'
    if (Test-Path -LiteralPath $userDataRoot) {
        foreach ($sidKey in @(Get-ChildItem -LiteralPath $userDataRoot -ErrorAction SilentlyContinue)) {
            $prods = Join-Path $sidKey.PSPath 'Products'
            if (-not (Test-Path -LiteralPath $prods)) { continue }
            foreach ($p in @(Get-ChildItem -LiteralPath $prods -ErrorAction SilentlyContinue)) {
                $props = Get-Item -LiteralPath (Join-Path $p.PSPath 'InstallProperties') -ErrorAction SilentlyContinue
                if ($props -and $props.GetValue('DisplayName') -eq 'ActaViva') {
                    $lines.Add("UserData\$($sidKey.PSChildName)\$($p.PSChildName) LocalPackage='$($props.GetValue('LocalPackage'))' InstallLocation='$($props.GetValue('InstallLocation'))'")
                }
            }
        }
    }
    if ($lines.Count -eq 0) {
        Write-Step "  [uninstall-dump $context] (none across HKCU64/HKCU32/HKLM64/HKLM32/UserData)"
    } else {
        Write-Step "  [uninstall-dump $context] $($lines.Count) record(s):"
        foreach ($l in $lines) { Write-Step "    $l" }
    }
}
function Assert-MsiLogHasRollback([string]$logPath, [string]$context, [bool]$requireInstallFiles) {
    Assert-True (Test-Path -LiteralPath $logPath) "Missing MSI log at $logPath ($context)"
    if ($requireInstallFiles) {
        $sawInstall = Select-String -LiteralPath $logPath -Pattern 'ActionStart\(Name=InstallFiles|Doing action: InstallFiles' -Quiet
        Assert-True $sawInstall "MSI log $logPath did not show InstallFiles executing ($context)"
    }
    $sawRollback = Select-String -LiteralPath $logPath -Pattern 'Action: Rollback|Executing op: ActionStart\(Name=Rollback|Rollback:|RollbackCleanup' -Quiet
    Assert-True $sawRollback "MSI log $logPath did not record rollback execution ($context)"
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
    $parts = @($action, "`"$msi`"")
    if ($extra) { $parts += $extra }
    $parts += @('/qn', '/norestart', '/l*v', "`"$logFile`"")
    return Invoke-Proc 'msiexec.exe' ($parts -join ' ') $step $expected
}
function Open-And-Close-GUI([string]$exe, [string]$homeDir, [string]$vpDir, [string]$roamingAppData, [bool]$expectRender, [string]$expectStatePath) {
    $lockPath = if ($homeDir) { "$homeDir\.pipeline.lock" } else { Join-Path (Split-Path $exe -Parent) 'data\library\.pipeline.lock' }
    if (Test-Path -LiteralPath $lockPath) { Remove-Item -LiteralPath $lockPath -Force }
    $info = [Diagnostics.ProcessStartInfo]::new($exe)
    $info.UseShellExecute = $false
    if ($homeDir) { $info.Environment['ACTAVIVA_HOME'] = $homeDir } else { $info.Environment.Remove('ACTAVIVA_HOME') | Out-Null }
    if ($vpDir) { $info.Environment['ACTAVIVA_VOICEPRINTS'] = $vpDir } else { $info.Environment.Remove('ACTAVIVA_VOICEPRINTS') | Out-Null }
    if ($roamingAppData) { $info.Environment['APPDATA'] = $roamingAppData }
    $app = [Diagnostics.Process]::Start($info)
    try {
        $deadline = [DateTime]::UtcNow.AddSeconds(60)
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

function Reset-ActaVivaInstallState([string]$reason) {
    Get-Process -Name 'ActaViva' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    $idx = 0
    foreach ($hive in $hkcuBase, $hkcuWowBase, $hklmBase, $hklmWowBase) {
        foreach ($entry in @(Get-UninstallEntries $hive)) {
            $idx++
            $keyName = $entry.PSChildName
            if ($keyName -match '^\{[0-9A-Fa-f-]+\}$') {
                $resetLog = Join-Path $logs ("reset_${reason}_${idx}.msi.log" -replace '[^a-zA-Z0-9._-]', '_')
                $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList "/x $keyName /qn /norestart /l*v `"$resetLog`"" -Wait -PassThru -ErrorAction SilentlyContinue
                if ($p) { Write-Step "  reset($reason): msiexec /x $keyName exit=$($p.ExitCode)" }
            } else {
                $uninst = [string]$entry.GetValue('UninstallString')
                if ($uninst) {
                    $cleanPath = $uninst.Trim().Trim('"')
                    if (Test-Path -LiteralPath $cleanPath) {
                        $p = Start-Process -FilePath $cleanPath -ArgumentList '/S' -Wait -PassThru -ErrorAction SilentlyContinue
                        Start-Sleep -Seconds 2
                        if ($p) { Write-Step "  reset($reason): $cleanPath /S exit=$($p.ExitCode)" }
                    }
                }
                Remove-Item -LiteralPath $entry.PSPath -Recurse -Force -ErrorAction SilentlyContinue
            }
        }
    }
    foreach ($name in $oldId, $newId) {
        Remove-ItemProperty "$hkcuBase\Run" -Name $name -ErrorAction SilentlyContinue
        Remove-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $name -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath "$desktop\ActaViva.lnk" -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath (Join-Path $userPrograms 'ActaViva.lnk') -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath (Join-Path $commonPrograms 'ActaViva.lnk') -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $defaultUserDir) { Remove-Item -LiteralPath $defaultUserDir -Recurse -Force -ErrorAction SilentlyContinue }
    if (Test-Path -LiteralPath $defaultMachineDir) { Remove-Item -LiteralPath $defaultMachineDir -Recurse -Force -ErrorAction SilentlyContinue }
    Remove-Item -LiteralPath 'HKCU:\Software\ActaViva' -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath 'HKLM:\Software\ActaViva' -Recurse -Force -ErrorAction SilentlyContinue
}

function Invoke-TestGroup([string]$name, [scriptblock]$body) {
    Write-Step "=== GROUP START: $name ==="
    $script:LastMsiLog = ''
    try {
        & $body
        Write-Step "=== GROUP PASS: $name ==="
        $script:GroupResults.Add(@{ Name = $name; Status = 'PASS'; Error = '' })
    } catch {
        $errText = "step='$($script:CurrentStep)' line=$($_.InvocationInfo.ScriptLineNumber): $($_.Exception.Message)"
        Write-Step "=== GROUP FAIL: $name ($errText) ==="
        if ($script:LastMsiLog -and (Test-Path -LiteralPath $script:LastMsiLog)) {
            Write-Host "[win-e2e] Relevant lines from $($script:LastMsiLog):"
            $interesting = Select-String -LiteralPath $script:LastMsiLog -Pattern 'Return value 3|Error [0-9]+|WixQuietExec|CAQuietExec|LaunchConditions|Rollback' | Select-Object -Last 30
            foreach ($m in $interesting) {
                Write-Host "  $($m.Line)"
                Add-Content -LiteralPath "$logs\summary.log" -Value "  [msi.log] $($m.Line)"
            }
        }
        $script:GroupResults.Add(@{ Name = $name; Status = 'FAIL'; Error = $errText })
    } finally {
        Reset-ActaVivaInstallState "after-$name"
    }
}

# Compile a tiny C# helper using P/Invoke MsiSetExternalUI to cancel MSI mid-InstallFiles.
# Note: MsiSetExternalUI's dwMessageFilter uses INSTALLLOGMODE_* flags (0x0100/0x0200/0x0400),
# while the callback's msgType high byte uses INSTALLMESSAGE_* (0x08000000/0x0A000000).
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
    public static extern uint MsiEnableLog(uint dwLogMode, string szLogFile, uint dwLogAttributes);
    [DllImport("msi.dll", CharSet = CharSet.Unicode)]
    public static extern uint MsiInstallProduct(string szPackagePath, string szCommandLine);
    public static uint InstallAndCancelOnCopy(string msiPath, string cmdLine, string logPath) {
        IntPtr hwnd = IntPtr.Zero;
        MsiSetInternalUI(2, ref hwnd); // INSTALLUILEVEL_NONE
        if (!string.IsNullOrEmpty(logPath)) {
            MsiEnableLog(0x00001FFF, logPath, 0);
        }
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
        // INSTALLLOGMODE_ACTIONSTART (0x0100) | INSTALLLOGMODE_ACTIONDATA (0x0200) | INSTALLLOGMODE_PROGRESS (0x0400)
        var prev = MsiSetExternalUI(handler, 0x00000100 | 0x00000200 | 0x00000400, IntPtr.Zero);
        try {
            return MsiInstallProduct(msiPath, cmdLine);
        } finally {
            MsiSetExternalUI(prev, 0, IntPtr.Zero);
            MsiEnableLog(0, null, 0);
            GC.KeepAlive(handler);
        }
    }
}
"@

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
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
    return $newCode
}

# Test-only MSI clone: injects WiX's built-in WixFailWhenDeferred (already exported
# by Wix4UtilCA_X64 inside the MSI) as a deferred action right before InstallFinalize,
# AFTER RemoveRegistryValues, RemoveFiles, InstallFiles, and WriteRegistryValues have
# all executed on disk. Never ships in production MSIs.
function New-FailingRollbackMSI([string]$srcMsi, [string]$dstMsi) {
    Copy-Item -LiteralPath $srcMsi -Destination $dstMsi -Force
    $installer = New-Object -ComObject WindowsInstaller.Installer
    $db = $installer.GetType().InvokeMember('OpenDatabase', 'InvokeMethod', $null, $installer, @($dstMsi, 1))
    $seqView = $db.GetType().InvokeMember('OpenView', 'InvokeMethod', $null, $db, @("SELECT ``Sequence`` FROM ``InstallExecuteSequence`` WHERE ``Action``='InstallFinalize'"))
    $seqView.GetType().InvokeMember('Execute', 'InvokeMethod', $null, $seqView, $null) | Out-Null
    $rec = $seqView.GetType().InvokeMember('Fetch', 'InvokeMethod', $null, $seqView, $null)
    $finalizeSeq = [int]$rec.GetType().InvokeMember('IntegerData', 'GetProperty', $null, $rec, @(1))
    $seqView.GetType().InvokeMember('Close', 'InvokeMethod', $null, $seqView, $null) | Out-Null
    $failSeq = $finalizeSeq - 5

    # Type 1025 = msidbCustomActionTypeDll (1) + msidbCustomActionTypeInScript/deferred (1024), Impersonate=yes, Return=check.
    $caView = $db.GetType().InvokeMember('OpenView', 'InvokeMethod', $null, $db, @("INSERT INTO ``CustomAction`` (``Action``,``Type``,``Source``,``Target``) VALUES ('TestForceRollbackDeferred',1025,'Wix4UtilCA_X64','WixFailWhenDeferred')"))
    $caView.GetType().InvokeMember('Execute', 'InvokeMethod', $null, $caView, $null) | Out-Null
    $caView.GetType().InvokeMember('Close', 'InvokeMethod', $null, $caView, $null) | Out-Null

    $ieView = $db.GetType().InvokeMember('OpenView', 'InvokeMethod', $null, $db, @("INSERT INTO ``InstallExecuteSequence`` (``Action``,``Condition``,``Sequence``) VALUES ('TestForceRollbackDeferred','NOT Installed',$failSeq)"))
    $ieView.GetType().InvokeMember('Execute', 'InvokeMethod', $null, $ieView, $null) | Out-Null
    $ieView.GetType().InvokeMember('Close', 'InvokeMethod', $null, $ieView, $null) | Out-Null

    $newPkg = ('{' + [Guid]::NewGuid().ToString().ToUpper() + '}')
    $sum = $db.GetType().InvokeMember('SummaryInformation', 'GetProperty', $null, $db, @(2))
    $sum.GetType().InvokeMember('Property', 'SetProperty', $null, $sum, @(9, $newPkg)) | Out-Null
    $sum.GetType().InvokeMember('Persist', 'InvokeMethod', $null, $sum, $null) | Out-Null
    $db.GetType().InvokeMember('Commit', 'InvokeMethod', $null, $db, $null) | Out-Null

    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($sum) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($ieView) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($caView) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($rec) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($seqView) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($db) | Out-Null
    [Runtime.InteropServices.Marshal]::FinalReleaseComObject($installer) | Out-Null
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
}

New-Item -ItemType Directory -Path $root -Force | Out-Null

# Seed an unrelated third-party startup entry to verify MSI uninstall only
# removes ActaViva's own Run / StartupApproved values and never touches others.
foreach ($p in "$hkcuBase\Run", "$hkcuBase\Explorer\StartupApproved\Run") {
    if (-not (Test-Path $p)) { New-Item $p -Force | Out-Null }
}
New-ItemProperty "$hkcuBase\Run" -Name $otherAppName -PropertyType String -Value $otherAppCmd -Force | Out-Null
New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $otherAppName -PropertyType Binary -Value $otherAppFlag -Force | Out-Null

try {
    Reset-ActaVivaInstallState 'initial'

    # 1. PORTABLE ZIP END-TO-END
    Invoke-TestGroup '1_Portable_ZIP_E2E' {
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

        $origLocal = $env:LOCALAPPDATA
        try {
            $env:LOCALAPPDATA = $cleanLocal
            Open-And-Close-GUI (Join-Path $appA 'ActaViva.exe') '' '' $cleanAppData $true (Join-Path $appA 'data\state\window-state.json')
        } finally { $env:LOCALAPPDATA = $origLocal }

        Assert-True (Test-Path -LiteralPath (Join-Path $appA 'data\library\actaviva.db')) 'Portable DB not beside exe'
        $wvEntries = @(Get-ChildItem -LiteralPath (Join-Path $appA 'data\webview2') -ErrorAction SilentlyContinue)
        Assert-True ($wvEntries.Count -gt 0) 'Portable WebView2 data dir beside exe is empty'
        Assert-True (Test-Path -LiteralPath (Join-Path $appA 'data\logs\actaviva.log')) 'Portable logs not beside exe'
        Assert-True (-not (Test-Path -LiteralPath (Join-Path $cleanAppData 'ActaViva'))) 'Portable wrote to host APPDATA'
        $hostWV = Join-Path $cleanLocal 'ActaViva\WebView2'
        if (Test-Path -LiteralPath $hostWV) {
            $hostWVItems = @(Get-ChildItem -LiteralPath $hostWV -Force -ErrorAction SilentlyContinue | ForEach-Object { $_.Name })
            Write-Step "Host LOCALAPPDATA WebView2 unexpectedly exists; entries=($($hostWVItems -join ', '))"
        }
        Assert-True (-not (Test-Path -LiteralPath $hostWV)) 'Portable left host LOCALAPPDATA WebView2 directory behind'
        Assert-True (-not (Test-Path -LiteralPath (Join-Path $cleanLocal 'ActaViva'))) 'Portable left empty host LOCALAPPDATA ActaViva directory behind'

        # Verify portable does NOT remove a pre-existing host LOCALAPPDATA\ActaViva file.
        $preExistLocal = Join-Path $root 'portable-host-local-preexist'
        New-Item -ItemType Directory -Path (Join-Path $preExistLocal 'ActaViva') -Force | Out-Null
        [IO.File]::WriteAllText((Join-Path $preExistLocal 'ActaViva\keep.txt'), 'preexist')

        $portProbe = Join-Path $appA 'data\library\portable.probe'
        [IO.File]::WriteAllText($portProbe, 'portable-ok')
        $otherSecretsDir = Join-Path $appA 'data\library\secrets'
        New-Item -ItemType Directory -Path $otherSecretsDir -Force | Out-Null
        $otherSlotFile = Join-Path $otherSecretsDir '000011112222333344445555.dpapi'
        $fakeDpapi = [Text.Encoding]::ASCII.GetBytes('unreadable-from-other-pc')
        [IO.File]::WriteAllBytes($otherSlotFile, $fakeDpapi)
        Move-Item -LiteralPath $appA -Destination $portB
        $origLocal = $env:LOCALAPPDATA
        try {
            $env:LOCALAPPDATA = $preExistLocal
            Open-And-Close-GUI (Join-Path $portB 'ActaViva.exe') '' '' $cleanAppData $true (Join-Path $portB 'data\state\window-state.json')
        } finally { $env:LOCALAPPDATA = $origLocal }
        Assert-True ((Get-Content -LiteralPath (Join-Path $preExistLocal 'ActaViva\keep.txt') -Raw) -eq 'preexist') 'Portable removed pre-existing host LOCALAPPDATA file'
        Assert-True (-not (Test-Path -LiteralPath (Join-Path $preExistLocal 'ActaViva\WebView2'))) 'Portable left newly created empty WebView2 inside pre-existing host ActaViva dir'
        Assert-True ((Get-Content -LiteralPath (Join-Path $portB 'data\library\portable.probe') -Raw) -eq 'portable-ok') 'Portable probe lost after move'
        $afterDpapi = [IO.File]::ReadAllBytes((Join-Path $portB 'data\library\secrets\000011112222333344445555.dpapi'))
        Assert-True (([Convert]::ToBase64String($afterDpapi)) -eq ([Convert]::ToBase64String($fakeDpapi))) 'Other machine DPAPI slot file was altered or deleted'
        $slotFiles = @(Get-ChildItem -LiteralPath (Join-Path $portB 'data\library\secrets') -Filter '*.dpapi' -File)
        Assert-True ($slotFiles.Count -ge 2) "Expected own machine DPAPI slot file alongside other machine file, found $($slotFiles.Count)"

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
    }

    # 2a. FRESH PER-USER MSI (ELEVATED RUNNERADMIN)
    Invoke-TestGroup '2a_Fresh_PerUser_MSI' {
        Invoke-Msi '/i' $CandidateMSI '' 'Fresh_PerUser_Install'
        Dump-AllUninstallEntries 'after Fresh_PerUser_Install'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultUserDir 'ActaViva.exe')) 'Per-user MSI exe missing'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultUserDir '.msi-managed')) 'Per-user MSI marker missing'
        Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 1) "Per-user MSI HKCU uninstall entry count != 1 (actual=$(@(Get-UninstallEntries $hkcuBase).Count))"
        $userLinks = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
        $commonLinksDuringUser = @(Get-ChildItem -LiteralPath $commonPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
        Assert-True ($userLinks.Count -eq 1) "Expected 1 per-user Start Menu shortcut, found $($userLinks.Count)"
        Assert-True ($commonLinksDuringUser.Count -eq 0) "Unexpected common Start Menu shortcut during per-user install ($($commonLinksDuringUser.Count))"
        Assert-True ($shell.CreateShortcut($userLinks[0].FullName).TargetPath -eq (Join-Path $defaultUserDir 'ActaViva.exe')) "Per-user Start Menu shortcut target mismatch: $($shell.CreateShortcut($userLinks[0].FullName).TargetPath)"
        $freshHome = Join-Path $root 'fresh-msi-home'
        $freshVP = Join-Path $root 'fresh-msi-vp'
        $freshCfg = Join-Path $root 'fresh-msi-cfg'
        New-Item -ItemType Directory -Path $freshHome, $freshVP, $freshCfg -Force | Out-Null
        [IO.File]::WriteAllText("$freshHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Open-And-Close-GUI (Join-Path $defaultUserDir 'ActaViva.exe') $freshHome $freshVP $freshCfg $true "$freshCfg\$newId\window-state.json"
        Invoke-Msi '/x' $CandidateMSI '' 'Fresh_PerUser_Uninstall'
        Dump-AllUninstallEntries 'after Fresh_PerUser_Uninstall'
        Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultUserDir 'ActaViva.exe'))) 'Per-user MSI exe remained after uninstall'
        Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 0) 'Per-user MSI uninstall entry remained'
        Assert-True (@(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -eq 0) 'Per-user Start Menu shortcut remained after uninstall'
        Assert-True (Test-Path -LiteralPath "$freshHome\settings.json") 'Uninstall deleted library'
        Assert-OtherStartupUntouched 'after fresh per-user uninstall'
    }

    # 2b. FRESH PER-MACHINE MSI
    Invoke-TestGroup '2b_Fresh_PerMachine_MSI' {
        Invoke-Msi '/i' $CandidateMSI 'ALLUSERS=1' 'Fresh_PerMachine_Install'
        Dump-AllUninstallEntries 'after Fresh_PerMachine_Install'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultMachineDir 'ActaViva.exe')) 'Per-machine MSI exe missing'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultMachineDir '.msi-managed')) 'Per-machine MSI marker missing'
        Assert-True (@(Get-UninstallEntries $hklmBase).Count -eq 1) "Per-machine MSI HKLM uninstall entry count != 1 (actual=$(@(Get-UninstallEntries $hklmBase).Count))"
        Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 0) "Unexpected HKCU uninstall entry during per-machine install"
        $commonLinks = @(Get-ChildItem -LiteralPath $commonPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
        $userLinksDuringMachine = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
        Assert-True ($commonLinks.Count -eq 1) "Expected 1 per-machine Start Menu shortcut, found $($commonLinks.Count)"
        Assert-True ($userLinksDuringMachine.Count -eq 0) "Unexpected per-user Start Menu shortcut during per-machine install ($($userLinksDuringMachine.Count))"
        Assert-True ($shell.CreateShortcut($commonLinks[0].FullName).TargetPath -eq (Join-Path $defaultMachineDir 'ActaViva.exe')) "Per-machine Start Menu shortcut target mismatch: $($shell.CreateShortcut($commonLinks[0].FullName).TargetPath)"
        Assert-True ((Read-Reg 'HKLM:\Software\Classes\actaviva\shell\open\command' '') -eq "`"$defaultMachineDir\ActaViva.exe`" `"%1`"") 'Per-machine URL handler missing'
        Invoke-Msi '/x' $CandidateMSI 'ALLUSERS=1' 'Fresh_PerMachine_Uninstall'
        Dump-AllUninstallEntries 'after Fresh_PerMachine_Uninstall'
        Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultMachineDir 'ActaViva.exe'))) 'Per-machine MSI exe remained after uninstall'
        Assert-True (@(Get-UninstallEntries $hklmBase).Count -eq 0) 'Per-machine MSI uninstall entry remained'
        Assert-True (@(Get-ChildItem -LiteralPath $commonPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -eq 0) 'Per-machine Start Menu shortcut remained after uninstall'
        Assert-OtherStartupUntouched 'after fresh per-machine uninstall'
    }

    # 3. IN-PLACE TAKEOVER FROM 0.8.4 (DEFAULT & CUSTOM DIR, LOGIN ENABLED/DISABLED)
    Invoke-TestGroup '3_Takeover_084_Default_And_Custom' {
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
            New-ItemProperty "$hkcuBase\Run" -Name $oldId -PropertyType String -Value $loginCmd -Force | Out-Null
            New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $oldId -PropertyType Binary -Value $flag -Force | Out-Null

            # Per-machine MSI must refuse while current user has legacy per-user EXE.
            Invoke-Msi '/i' $CandidateMSI 'ALLUSERS=1' "Block_PerMachine_Over_084_$loc" @(1603)
            Assert-True ((Get-FileHash $exe).Hash -eq $oldExeHash) 'Blocked per-machine MSI modified old EXE'

            # Per-user MSI takes over in place.
            Invoke-Msi '/i' $CandidateMSI '' "Takeover_084_$loc"
            Dump-AllUninstallEntries "after Takeover_084_$loc"
            Assert-True ((Get-FileHash $exe).Hash -ne $oldExeHash) "ActaViva.exe not overwritten ($loc)"
            Assert-True ((Get-FileHash "$dir\Sqlitecore.dll").Hash -ne $oldSqliteHash -or (Test-Path "$dir\tinyasr.dll")) "DLLs not updated ($loc)"
            Assert-True (Test-Path -LiteralPath "$dir\.msi-managed") "MSI marker missing ($loc)"
            Assert-True (-not (Test-Path -LiteralPath "$dir\Uninstall.exe")) "Legacy Uninstall.exe remained ($loc)"
            Assert-True (-not (Test-Path -LiteralPath "$dir\.mygo-files")) "Legacy .mygo-files remained ($loc)"
            if ($loc -eq 'custom') {
                Assert-True ((Test-Path -LiteralPath $userKeepFile) -and (Get-FileHash $userKeepFile).Hash -eq $userKeepHash) 'Custom dir user file deleted during takeover'
                Assert-True ((Test-Path -LiteralPath $userKeepSub) -and (Get-FileHash $userKeepSub).Hash -eq $userKeepSubHash) 'Custom dir user subfolder file deleted during takeover'
                Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\ActaViva.exe")) 'Custom-dir takeover also created default dir copy'
            }
            Assert-True (-not (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId")) "Old Uninstall key remained ($loc)"
            Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 1) "Expected 1 HKCU Uninstall entry after takeover ($loc), actual=$(@(Get-UninstallEntries $hkcuBase).Count)"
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
            Assert-True (@(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -eq 0) "Start Menu shortcut remained after MSI uninstall ($loc)"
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
    }

    # 4. IN-PLACE TAKEOVER FROM v0.9.1-rc.1 (SAME VERSION EXE + UNVERSIONED DLL)
    Invoke-TestGroup '4_Takeover_091_RC1' {
        $rcFx = Join-Path $root 'takeover-rc1'
        $rcHome = "$rcFx\library"; $rcVP = "$rcFx\voices"; $rcCfg = "$rcFx\config"
        New-Item -ItemType Directory -Path $rcHome, $rcVP, $rcCfg -Force | Out-Null
        [IO.File]::WriteAllText("$rcHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Invoke-Proc $PreviousRC1Exe '/S' 'Install_091_rc1'
        $rcExe = "$defaultUserDir\ActaViva.exe"
        $rcExeHash = (Get-FileHash $rcExe).Hash
        # Mutate unversioned DLL in place to prove REINSTALLMODE=amus forcibly replaces unversioned DLLs.
        [IO.File]::WriteAllBytes("$defaultUserDir\Sqlitecore.dll", [Text.Encoding]::ASCII.GetBytes('stale-unversioned-dll'))
        $staleDllHash = (Get-FileHash "$defaultUserDir\Sqlitecore.dll").Hash
        Invoke-Msi '/i' $CandidateMSI '' 'Takeover_091_rc1'
        Dump-AllUninstallEntries 'after Takeover_091_rc1'
        Assert-True ((Get-FileHash $rcExe).Hash -ne $rcExeHash) 'Same-version ActaViva.exe was NOT replaced'
        Assert-True ((Get-FileHash "$defaultUserDir\Sqlitecore.dll").Hash -ne $staleDllHash) 'Unversioned Sqlitecore.dll was NOT replaced'
        Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe")) 'rc.1 Uninstall.exe remained'
        Assert-True (-not (Test-Path -LiteralPath "$hkcuBase\Uninstall\$newId")) 'rc.1 NSIS Uninstall key remained'
        Assert-True (@(Get-UninstallEntries $hkcuBase).Count -eq 1) "Expected 1 HKCU Uninstall entry after rc.1 takeover, actual=$(@(Get-UninstallEntries $hkcuBase).Count)"
        Open-And-Close-GUI $rcExe $rcHome $rcVP $rcCfg $true "$rcCfg\$newId\window-state.json"
        Invoke-Msi '/x' $CandidateMSI '' 'Uninstall_After_rc1'
    }

    # 5. SAME-VERSION (0.9.1), DIFFERENT-PRODUCTCODE MSI UPGRADE + LOGIN CLEANUP
    Invoke-TestGroup '5_SameVersion_DifferentProductCode_Upgrade' {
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
            Dump-AllUninstallEntries ("after SameVer_First_" + $scCase.Name)
            Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe')) "First same-version MSI missing in $($scCase.ExpectedDir)"
            $firstEntries = @(Get-UninstallEntries $scCase.Hive)
            Assert-True ($firstEntries.Count -eq 1) "Expected 1 uninstall entry after first MSI ($($scCase.Name)), actual=$($firstEntries.Count)"
            $firstCode = $firstEntries[0].PSChildName

            # Seed app-managed Open-at-Login state (enabled or disabled) before same-version upgrade.
            $svLoginCmd = "`"$(Join-Path $scCase.ExpectedDir 'ActaViva.exe')`" --mygo-opened-at-login"
            $svFlag = [byte[]]::new(12); $svFlag[0] = if ($scCase.LoginEnabled) { 2 } else { 3 }
            New-ItemProperty "$hkcuBase\Run" -Name $newId -PropertyType String -Value $svLoginCmd -Force | Out-Null
            New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $newId -PropertyType Binary -Value $svFlag -Force | Out-Null

            # Upgrade with same version (0.9.1) and different ProductCode (no INSTALLFOLDER passed for custom dir).
            Invoke-Msi '/i' $secondMsi $scCase.UpgradeExtra ("SameVer_Second_" + $scCase.Name)
            Dump-AllUninstallEntries ("after SameVer_Second_" + $scCase.Name)
            $afterEntries = @(Get-UninstallEntries $scCase.Hive)
            Assert-True ($afterEntries.Count -eq 1) "Expected 1 uninstall entry after same-version upgrade ($($scCase.Name)), found $($afterEntries.Count)"
            Assert-True ($afterEntries[0].PSChildName -eq $secondProductCode -and $afterEntries[0].PSChildName -ne $firstCode) "Expected ProductCode $secondProductCode after same-version upgrade ($($scCase.Name)), got $($afterEntries[0].PSChildName)"
            Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe')) "Expected install dir preserved ($($scCase.ExpectedDir))"
            Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir '.msi-managed')) "Expected .msi-managed in $($scCase.ExpectedDir)"
            Assert-True ((Get-Content -LiteralPath $svProbe -Raw) -eq ('same-version-probe-' + $scCase.Name)) "Library probe changed ($($scCase.Name))"
            Assert-True (Test-Path -LiteralPath (Join-Path $svHome 'settings.json')) "Settings missing ($($scCase.Name))"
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
    }

    # 6. ROLLBACK SAFETY: POST-COPY DEFERRED FAILURE, DISK WRITE FAILURE, USER CANCEL
    Invoke-TestGroup '6_Rollback_Safety' {
        $rbFx = Join-Path $root 'rollback-084'
        $rbHome = "$rbFx\library"; $rbVP = "$rbFx\voices"; $rbCfg = "$rbFx\config"
        New-Item -ItemType Directory -Path $rbHome, $rbVP, $rbCfg -Force | Out-Null
        [IO.File]::WriteAllText("$rbHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Invoke-Proc $Previous084Exe '/S' 'Install_084_For_Rollback'
        $rbExe = "$defaultUserDir\ActaViva.exe"
        $rbOrigExeHash = (Get-FileHash $rbExe).Hash
        $rbOrigUninstHash = (Get-FileHash "$defaultUserDir\Uninstall.exe").Hash

        # 6a. Deterministic failure AFTER InstallFiles & LegacyNSISCleanup using a test-only
        # cloned MSI with deferred WixFailWhenDeferred right before InstallFinalize.
        $failMsi = Join-Path $root 'ActaViva-force-rollback.msi'
        New-FailingRollbackMSI $CandidateMSI $failMsi
        Invoke-Msi '/i' $failMsi '' 'Rollback_PostCopy_Deferred_Failure' @(1603)
        Assert-MsiLogHasRollback $script:LastMsiLog '6a post-copy deferred failure' $true
        Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'Post-copy rollback did not restore 0.8.4 ActaViva.exe'
        Assert-True ((Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") -and ((Get-FileHash "$defaultUserDir\Uninstall.exe").Hash -eq $rbOrigUninstHash)) 'Post-copy rollback did not restore Uninstall.exe'
        Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\.msi-managed")) 'Post-copy rollback left .msi-managed behind'
        Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'Post-copy rollback did not restore 0.8.4 Uninstall key'
        Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
        Write-Step 'PASS: 6a Post-copy deferred failure rollback'

        # 6b. Disk write failure: deny write on ActaViva.exe so InstallFiles fails mid-copy.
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
        Assert-MsiLogHasRollback $script:LastMsiLog '6b disk write failure' $true
        Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'Disk-write rollback did not preserve 0.8.4 ActaViva.exe'
        Assert-True (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") 'Disk-write rollback lost Uninstall.exe'
        Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'Disk-write rollback lost 0.8.4 Uninstall key'
        Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
        Write-Step 'PASS: 6b Disk write failure rollback'

        # 6c. User cancel during InstallFiles via MsiSetExternalUI (with verbose MSI log).
        $cancelLog = Join-Path $logs 'Rollback_UserCancel_InstallFiles.msi.log'
        $script:LastMsiLog = $cancelLog
        $cancelCode = [MsiCancelHelper]::InstallAndCancelOnCopy($CandidateMSI, 'REBOOT=ReallySuppress', $cancelLog)
        Write-Step "User cancel test exit=$cancelCode"
        Assert-True ($cancelCode -eq 1602) "Expected 1602 ERROR_INSTALL_USEREXIT, got $cancelCode"
        Assert-MsiLogHasRollback $cancelLog '6c user cancel' $true
        Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'User-cancel rollback did not restore 0.8.4 ActaViva.exe'
        Assert-True (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") 'User-cancel rollback did not restore Uninstall.exe'
        Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\.msi-managed")) 'User-cancel rollback left .msi-managed behind'
        Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'User-cancel rollback did not restore 0.8.4 Uninstall key'
        Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
        Write-Step 'PASS: 6c User cancel rollback'
    }

    # 7. RUNNING APP DURING SILENT MSI INSTALL & LEGACY EXE OVER MSI OBSERVATION
    Invoke-TestGroup '7_Running_App_And_Legacy_EXE_Over_MSI' {
        # 7a. Running NEW 0.9.1 MSI app closed by silent same-version MSI upgrade:
        # must succeed with exit=0, and the running 0.9.1 app must exit cleanly (code 0, no panic).
        $newFx = Join-Path $root 'running-new-091'
        $newHome = "$newFx\library"; $newVP = "$newFx\voices"; $newCfg = "$newFx\config"
        New-Item -ItemType Directory -Path $newHome, $newVP, $newCfg -Force | Out-Null
        [IO.File]::WriteAllText("$newHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Invoke-Msi '/i' $CandidateMSI '' 'Install_091_For_Running_Test'
        $upgradeMsi = Join-Path $root 'ActaViva-running-upgrade.msi'
        $null = New-ClonedProductCodeMSI $CandidateMSI $upgradeMsi

        $newExe = "$defaultUserDir\ActaViva.exe"
        $newInfo = [Diagnostics.ProcessStartInfo]::new($newExe)
        $newInfo.UseShellExecute = $false
        $newInfo.RedirectStandardOutput = $true
        $newInfo.RedirectStandardError = $true
        $newInfo.Environment['ACTAVIVA_HOME'] = $newHome
        $newInfo.Environment['ACTAVIVA_VOICEPRINTS'] = $newVP
        $newInfo.Environment['APPDATA'] = $newCfg
        $runningNew = [Diagnostics.Process]::Start($newInfo)
        try {
            $stdoutTask = $runningNew.StandardOutput.ReadToEndAsync()
            $stderrTask = $runningNew.StandardError.ReadToEndAsync()
            $limit = [DateTime]::UtcNow.AddSeconds(45)
            do { Start-Sleep -Milliseconds 200; $runningNew.Refresh() } until (($runningNew.MainWindowHandle -ne [IntPtr]::Zero -and (Test-Path -LiteralPath "$newHome\.pipeline.lock")) -or [DateTime]::UtcNow -gt $limit)
            Assert-True ($runningNew.MainWindowHandle -ne [IntPtr]::Zero) 'Could not open 0.9.1 for running-app test'
            $upExit = Invoke-Msi '/i' $upgradeMsi '' 'Silent_Upgrade_While_091_Running' @(0)
            $exitedInTime = $runningNew.WaitForExit(15000)
            $newOut = $stdoutTask.GetAwaiter().GetResult()
            $newErr = $stderrTask.GetAwaiter().GetResult()
            Write-Step "7a 0.9.1 running-app upgrade: msiExit=$upExit appExited=$exitedInTime appExitCode=$($runningNew.ExitCode)"
            Assert-True $exitedInTime 'Running 0.9.1 app did not exit during silent MSI upgrade'
            Assert-True ($runningNew.ExitCode -eq 0) "Running 0.9.1 app exited non-zero ($($runningNew.ExitCode)): $newErr"
            Assert-True (($newOut + "`n" + $newErr) -notmatch 'panic:') "Running 0.9.1 app panicked on shutdown: $newErr"
        } finally {
            if (-not $runningNew.HasExited) { $runningNew.Kill($true) }
            $runningNew.Dispose()
        }
        Reset-ActaVivaInstallState 'between-7a-7b'

        # 7b. Running legacy 0.8.4 EXE closed by silent 0.9.1 MSI takeover:
        # install must succeed with exit=0 and close 0.8.4; 0.8.4 itself has a known unfixable
        # shutdown panic in watchTouched (fixed in 0.9.1 above), so log 0.8.4's exit/stderr explicitly.
        $runFx = Join-Path $root 'running-legacy-084'
        $runHome = "$runFx\library"; $runVP = "$runFx\voices"; $runCfg = "$runFx\config"
        New-Item -ItemType Directory -Path $runHome, $runVP, $runCfg -Force | Out-Null
        [IO.File]::WriteAllText("$runHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Invoke-Proc $Previous084Exe '/S' 'Install_084_For_Running_Test'
        $runExe = "$defaultUserDir\ActaViva.exe"
        $runInfo = [Diagnostics.ProcessStartInfo]::new($runExe)
        $runInfo.UseShellExecute = $false
        $runInfo.RedirectStandardOutput = $true
        $runInfo.RedirectStandardError = $true
        $runInfo.Environment['ACTAVIVA_HOME'] = $runHome
        $runInfo.Environment['ACTAVIVA_VOICEPRINTS'] = $runVP
        $runInfo.Environment['APPDATA'] = $runCfg
        $running = [Diagnostics.Process]::Start($runInfo)
        try {
            $oldOutTask = $running.StandardOutput.ReadToEndAsync()
            $oldErrTask = $running.StandardError.ReadToEndAsync()
            $limit = [DateTime]::UtcNow.AddSeconds(45)
            do { Start-Sleep -Milliseconds 200; $running.Refresh() } until ($running.MainWindowHandle -ne [IntPtr]::Zero -or [DateTime]::UtcNow -gt $limit)
            Assert-True ($running.MainWindowHandle -ne [IntPtr]::Zero) 'Could not open 0.8.4 for running-app test'
            $runExit = Invoke-Msi '/i' $CandidateMSI '' 'Silent_Takeover_While_084_Running' @(0)
            $oldExited = $running.WaitForExit(15000)
            $oldErr = $oldErrTask.GetAwaiter().GetResult()
            $oldPanicked = $oldErr -match 'panic:'
            Write-Step "7b legacy 0.8.4 running-app takeover: msiExit=$runExit appExited=$oldExited appExitCode=$($running.ExitCode) known084ShutdownPanic=$oldPanicked"
            Assert-True $oldExited 'Running 0.8.4 app did not exit during silent MSI takeover'
        } finally {
            if (-not $running.HasExited) { $running.Kill($true) }
            $running.Dispose()
        }

        # 7c. Observation: user mistakenly runs old 0.8.4 EXE after 0.9.1 MSI is installed.
        Assert-True (Test-Path -LiteralPath "$defaultUserDir\.msi-managed") '0.9.1 MSI not installed before 7c observation'
        $msiHashBefore = (Get-FileHash "$defaultUserDir\ActaViva.exe").Hash
        Invoke-Proc $Previous084Exe '/S' 'Observe_Legacy_084_Over_MSI'
        $msiHashAfter = (Get-FileHash "$defaultUserDir\ActaViva.exe").Hash
        Dump-AllUninstallEntries 'after Observe_Legacy_084_Over_MSI'
        Write-Step "7c Observed after running old 0.8.4 EXE over Per-User MSI: exeOverwritten=$($msiHashBefore -ne $msiHashAfter), libraryIntact=$(Test-Path "$runHome\settings.json")"
    }

    # 8. NON-ADMINISTRATOR STANDARD USER: PER-USER INSTALL & 0.8.4 TAKEOVER
    Invoke-TestGroup '8_NonAdmin_PerUser_Install_And_Takeover' {
        $stdUser = 'actaviva_std'
        $stdPass = 'AvTest!9xK2#mQ7p'
        $stageDir = 'C:\Users\Public\actaviva-nonadmin'
        if (Test-Path -LiteralPath $stageDir) { Remove-Item -LiteralPath $stageDir -Recurse -Force }
        New-Item -ItemType Directory -Path "$stageDir\logs" -Force | Out-Null
        Copy-Item -LiteralPath $CandidateMSI -Destination "$stageDir\ActaViva.msi" -Force
        Copy-Item -LiteralPath $Previous084Exe -Destination "$stageDir\setup-0.8.4.exe" -Force

        # Grant standard user full control on staging folder and ensure Secondary Logon service is running.
        & net user $stdUser /delete 2>$null | Out-Null
        & net user $stdUser $stdPass /add /y | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "net user add $stdUser failed ($LASTEXITCODE)" }
        & icacls $stageDir /grant "${stdUser}:(OI)(CI)F" /T /Q | Out-Null
        Start-Service -Name 'seclogon' -ErrorAction SilentlyContinue

        $childScript = @'
$ErrorActionPreference = 'Stop'
$stage = 'C:\Users\Public\actaviva-nonadmin'
$logDir = "$stage\logs"
$msi = "$stage\ActaViva.msi"
$exe084 = "$stage\setup-0.8.4.exe"
$oldId = 'dev.actaviva.app'
$newId = 'moe.kiwi.actaviva'
$hkcuBase = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
$hklmBase = 'HKLM:\Software\Microsoft\Windows\CurrentVersion'
$userDir = Join-Path $env:LOCALAPPDATA 'Programs\ActaViva'
$userPrograms = [Environment]::GetFolderPath('Programs')
$commonPrograms = [Environment]::GetFolderPath('CommonPrograms')
$shell = New-Object -ComObject WScript.Shell

$principal = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
$isAdmin = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
Write-Host "[nonadmin] whoami=$(whoami) isAdmin=$isAdmin LOCALAPPDATA=$env:LOCALAPPDATA"
if ($isAdmin) { throw 'Expected non-administrator user' }

function Get-Entries($base) {
    Get-ChildItem -LiteralPath "$base\Uninstall" -ErrorAction SilentlyContinue | Where-Object {
        $_.PSChildName -in @($oldId, $newId) -or $_.GetValue('DisplayName') -eq 'ActaViva'
    }
}
function Dump-Hives($tag) {
    foreach ($pair in @(@('HKCU64', $hkcuBase), @('HKCU32', 'HKCU:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'), @('HKLM64', $hklmBase), @('HKLM32', 'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'))) {
        $es = @(Get-Entries $pair[1])
        foreach ($e in $es) {
            Write-Host "[nonadmin][$tag] $($pair[0])\$($e.PSChildName) DisplayName='$($e.GetValue('DisplayName'))' InstallLocation='$($e.GetValue('InstallLocation'))'"
        }
    }
}
function Run-Msi($act, $step, [int[]]$expect = @(0)) {
    $lf = "$logDir\$step.msi.log"
    $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList "$act `"$msi`" /qn /norestart /l*v `"$lf`"" -Wait -PassThru
    Write-Host "[nonadmin] $step exit=$($p.ExitCode)"
    if ($p.ExitCode -notin $expect) { throw "$step exited $($p.ExitCode)" }
    return $lf
}

# A. Fresh non-admin per-user MSI install
$freshLog = Run-Msi '/i' 'NonAdmin_Fresh_Install'
Dump-Hives 'fresh-install'
$privMatch = Select-String -LiteralPath $freshLog -Pattern 'Property\(S\): Privileged = 1' -Quiet
Write-Host "[nonadmin] Privileged=1 in fresh log: $privMatch"
if ($privMatch) { throw 'Non-admin install unexpectedly ran with Privileged=1' }
if (-not (Test-Path -LiteralPath "$userDir\ActaViva.exe")) { throw 'Non-admin exe missing' }
if (-not (Test-Path -LiteralPath "$userDir\.msi-managed")) { throw 'Non-admin .msi-managed missing' }
$cuCount = @(Get-Entries $hkcuBase).Count
$lmCount = @(Get-Entries $hklmBase).Count
if ($cuCount -ne 1 -or $lmCount -ne 0) { throw "Non-admin uninstall entries mismatch: HKCU=$cuCount HKLM=$lmCount" }
$links = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
if ($links.Count -ne 1 -or $shell.CreateShortcut($links[0].FullName).TargetPath -ne "$userDir\ActaViva.exe") {
    throw "Non-admin Start Menu shortcut mismatch (count=$($links.Count))"
}
$null = Run-Msi '/x' 'NonAdmin_Fresh_Uninstall'
if (Test-Path -LiteralPath "$userDir\ActaViva.exe") { throw 'Non-admin exe remained after uninstall' }
if (@(Get-Entries $hkcuBase).Count -ne 0) { throw 'Non-admin HKCU uninstall entry remained after uninstall' }
if (@(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -ne 0) { throw 'Non-admin Start Menu shortcut remained' }

# B. Non-admin 0.8.4 EXE -> 0.9.1 MSI in-place takeover
$p084 = Start-Process -FilePath $exe084 -ArgumentList '/S' -Wait -PassThru
if ($p084.ExitCode -ne 0) { throw "Non-admin 0.8.4 install exited $($p084.ExitCode)" }
$oldHash = (Get-FileHash "$userDir\ActaViva.exe").Hash
$null = Run-Msi '/i' 'NonAdmin_Takeover_084'
Dump-Hives 'takeover-084'
if ((Get-FileHash "$userDir\ActaViva.exe").Hash -eq $oldHash) { throw 'Non-admin takeover did not overwrite 0.8.4 exe' }
if (Test-Path -LiteralPath "$userDir\Uninstall.exe") { throw 'Non-admin takeover left Uninstall.exe behind' }
if (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") { throw 'Non-admin takeover left dev.actaviva.app Uninstall key behind' }
if (@(Get-Entries $hkcuBase).Count -ne 1) { throw "Non-admin takeover HKCU uninstall count != 1 ($(@(Get-Entries $hkcuBase).Count))" }
$null = Run-Msi '/x' 'NonAdmin_Takeover_Uninstall'
if (Test-Path -LiteralPath "$userDir\ActaViva.exe") { throw 'Non-admin takeover uninstall left exe behind' }
Write-Host '[nonadmin] ALL NON-ADMIN CHECKS PASSED'
'@
        Set-Content -LiteralPath "$stageDir\run-nonadmin.ps1" -Value $childScript -Encoding utf8

        try {
            $secPwd = ConvertTo-SecureString $stdPass -AsPlainText -Force
            $pwshExe = (Get-Command pwsh).Source
            $psi = [Diagnostics.ProcessStartInfo]::new($pwshExe, "-NoProfile -ExecutionPolicy Bypass -File `"$stageDir\run-nonadmin.ps1`"")
            $psi.UseShellExecute = $false
            $psi.LoadUserProfile = $true
            $psi.UserName = $stdUser
            $psi.Password = $secPwd
            $psi.WorkingDirectory = $stageDir
            $psi.RedirectStandardOutput = $true
            $psi.RedirectStandardError = $true
            $proc = [Diagnostics.Process]::Start($psi)
            try {
                $outTask = $proc.StandardOutput.ReadToEndAsync()
                $errTask = $proc.StandardError.ReadToEndAsync()
                if (-not $proc.WaitForExit(180000)) { $proc.Kill($true); throw 'Non-admin helper timed out' }
                $stdOut = $outTask.GetAwaiter().GetResult()
                $stdErr = $errTask.GetAwaiter().GetResult()
                Set-Content -LiteralPath "$logs\nonadmin.log" -Value ($stdOut + "`n--- STDERR ---`n" + $stdErr) -Encoding utf8
                foreach ($line in ($stdOut -split "`r?`n")) { if ($line) { Write-Step "  $line" } }
                if ($stdErr.Trim()) { Write-Step "  [nonadmin stderr] $($stdErr.Trim())" }
                Assert-True ($proc.ExitCode -eq 0) "Non-admin test failed with exit $($proc.ExitCode)"
            } finally { $proc.Dispose() }
        } finally {
            Get-ChildItem -LiteralPath "$stageDir\logs" -Filter '*.msi.log' -ErrorAction SilentlyContinue |
                Copy-Item -Destination $logs -Force -ErrorAction SilentlyContinue
            Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue
            & net user $stdUser /delete 2>$null | Out-Null
            $prof = Get-CimInstance -ClassName Win32_UserProfile -ErrorAction SilentlyContinue | Where-Object { $_.LocalPath -like "*\$stdUser" }
            if ($prof) { $prof | Remove-CimInstance -ErrorAction SilentlyContinue }
        }
    }

    Assert-OtherStartupUntouched 'at end of suite'
} finally {
    Remove-ItemProperty "$hkcuBase\Run" -Name $otherAppName -ErrorAction SilentlyContinue
    Remove-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $otherAppName -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $root -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Step '=== WINDOWS E2E GROUP SUMMARY ==='
$failedGroups = @()
foreach ($g in $script:GroupResults) {
    $line = "  [$($g.Status)] $($g.Name)"
    if ($g.Error) { $line += " -- $($g.Error)" }
    Write-Step $line
    if ($g.Status -ne 'PASS') { $failedGroups += $g.Name }
}
if ($failedGroups.Count -gt 0) {
    throw "Windows E2E failed in $($failedGroups.Count) group(s): $($failedGroups -join ', ')"
}
Write-Step 'ALL WINDOWS MSI AND PORTABLE TESTS PASSED'
