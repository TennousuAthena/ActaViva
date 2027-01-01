# End-to-end Windows verification for MSI (non-administrator per-user install,
# disk-write rollback & 0.8.4 takeover; elevated per-user & per-machine install;
# in-place takeover from 0.8.4 default/custom & 0.9.1-rc.1; same-version
# different-ProductCode upgrade; post-copy deferred & user-cancel rollback;
# running app graceful close without panic; post-MSI legacy EXE observation)
# plus Windows Portable ZIP.
#
# Independent groups continue running if an earlier group fails, with full machine
# cleanup between groups, bounded timeouts on every wait, immediate log flushing,
# and non-zero exit at the end if any group failed.
#
# Never run on a developer workstation; requires a disposable GitHub-hosted runner.
param(
    [string]$CandidateMSI = '',
    [string]$CandidatePortableZip = '',
    [string]$Previous084Exe = 'previous/actaviva-setup-0.8.4-amd64.exe',
    [string]$PreviousRC1Exe = 'previous/actaviva-setup-0.9.1-amd64.exe',
    [switch]$SelfTest
)
$ErrorActionPreference = 'Stop'
if (-not $SelfTest -and ($env:GITHUB_ACTIONS -ne 'true' -or $env:UPGRADE_RUNNER -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows')) {
    throw 'A disposable GitHub-hosted Windows runner is required'
}

$oldId = 'dev.actaviva.app'
$newId = 'moe.kiwi.actaviva'
$hkcuBase = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
$hklmBase = 'HKLM:\Software\Microsoft\Windows\CurrentVersion'
$hkcuWowBase = 'HKCU:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'
$hklmWowBase = 'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'
$extensions = 'm4a mp3 wav aac flac ogg opus amr caf aiff mp4 mov m4v mkv webm'.Split(' ')
$utf8NoBom = [Text.UTF8Encoding]::new($false)
$script:CurrentStep = 'init'
$script:LastMsiLog = ''
$script:ExpectingFailure = $false
$script:SuiteDeadline = [DateTime]::UtcNow.AddMinutes(15)
$script:GroupResults = [Collections.Generic.List[hashtable]]::new()
$otherAppName = 'ActaVivaTestOtherApp'
$otherAppCmd = '"C:\Program Files\OtherApp\other.exe" --background'
$otherAppFlag = [byte[]](2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)

if ($SelfTest) {
    $root = Join-Path ([IO.Path]::GetTempPath()) ('actaviva-win-e2e-selftest-' + [Guid]::NewGuid().ToString('N'))
    $logs = (New-Item -Path (Join-Path $root 'logs') -ItemType Directory -Force).FullName
    $summaryPath = Join-Path $logs 'summary.log'
    $currentSid = 'S-1-5-21-1000-2000-3000-500'
} else {
    $userPrograms = [Environment]::GetFolderPath('Programs')
    $commonPrograms = [Environment]::GetFolderPath('CommonPrograms')
    $desktop = [Environment]::GetFolderPath('DesktopDirectory')
    $defaultUserDir = Join-Path $env:LOCALAPPDATA 'Programs\ActaViva'
    $defaultMachineDir = Join-Path $env:ProgramFiles 'ActaViva'
    $currentSid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    $root = Join-Path $env:RUNNER_TEMP ('actaviva-win-e2e-' + [Guid]::NewGuid().ToString('N'))
    $logs = (New-Item -Path 'windows-e2e-logs' -ItemType Directory -Force).FullName
    $summaryPath = Join-Path $logs 'summary.log'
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
}

function Write-Step([string]$msg) {
    $script:CurrentStep = $msg
    $stamp = [DateTime]::UtcNow.ToString('HH:mm:ss')
    $line = "[$stamp] $msg"
    Write-Host "[win-e2e] $line"
    [IO.File]::AppendAllText($summaryPath, $line + "`r`n", $utf8NoBom)
}
function Assert-True([bool]$ok, [string]$what) {
    if (-not $ok) {
        if ($script:ExpectingFailure) {
            Write-Step "SELF-TEST EXPECTED-FAIL: $what"
        } else {
            Write-Step "FAIL: $what"
        }
        throw $what
    }
}
function Read-Reg($path, $name) {
    $k = Get-Item -LiteralPath $path -ErrorAction SilentlyContinue
    if ($k) { return $k.GetValue($name) }
    return $null
}
function Read-TextShared([string]$path) {
    if (-not (Test-Path -LiteralPath $path)) { return '' }
    $fs = [IO.FileStream]::new($path, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::ReadWrite)
    try {
        $sr = [IO.StreamReader]::new($fs, [Text.Encoding]::UTF8, $true)
        try { return $sr.ReadToEnd() } finally { $sr.Dispose() }
    } finally { $fs.Dispose() }
}
function Dump-RelevantProcesses([string]$context) {
    Write-Step "  [proc-dump $context]"
    try {
        $procs = @(Get-CimInstance -ClassName Win32_Process -Filter "Name='ActaViva.exe' OR Name='msiexec.exe' OR Name='msedgewebview2.exe'" -ErrorAction SilentlyContinue)
        if ($procs.Count -eq 0) {
            Write-Step '    (no ActaViva/msiexec/msedgewebview2 processes)'
            return
        }
        foreach ($p in $procs) {
            $cmd = [string]$p.CommandLine
            if ($cmd.Length -gt 220) { $cmd = $cmd.Substring(0, 220) + '...' }
            Write-Step "    pid=$($p.ProcessId) ppid=$($p.ParentProcessId) name=$($p.Name) exe='$($p.ExecutablePath)' cmd='$cmd'"
        }
    } catch {
        Write-Step "    (proc-dump error: $($_.Exception.Message))"
    }
}
function Wait-DirProcessesReleased([string]$dir, [int]$timeoutSec = 20) {
    $norm = [IO.Path]::GetFullPath($dir).TrimEnd('\')
    $deadline = [DateTime]::UtcNow.AddSeconds($timeoutSec)
    $started = [DateTime]::UtcNow
    $sawWebView = $false
    while ($true) {
        $procs = @(Get-CimInstance -ClassName Win32_Process -Filter "Name='ActaViva.exe' OR Name='msedgewebview2.exe'" -ErrorAction SilentlyContinue)
        $avHolding = @($procs | Where-Object {
            $_.Name -ieq 'ActaViva.exe' -and (
                ($_.ExecutablePath -and $_.ExecutablePath.StartsWith($norm, [StringComparison]::OrdinalIgnoreCase)) -or
                ($_.CommandLine -and $_.CommandLine.IndexOf($norm, [StringComparison]::OrdinalIgnoreCase) -ge 0)
            )
        })
        if ($avHolding.Count -gt 0) {
            if ([DateTime]::UtcNow -gt $deadline) {
                Dump-RelevantProcesses "timeout waiting for ActaViva.exe in $norm"
                throw "ActaViva.exe still running in $norm after ${timeoutSec}s (product bug)"
            }
            Start-Sleep -Milliseconds 250
            continue
        }
        $wvHolding = @($procs | Where-Object {
            $_.Name -ieq 'msedgewebview2.exe' -and $_.CommandLine -and $_.CommandLine.IndexOf($norm, [StringComparison]::OrdinalIgnoreCase) -ge 0
        })
        if ($wvHolding.Count -eq 0) {
            if ($sawWebView) {
                $ms = [int]([DateTime]::UtcNow - $started).TotalMilliseconds
                Write-Step "  WebView2 child processes for $norm exited after ${ms}ms"
            }
            return
        }
        $sawWebView = $true
        if ([DateTime]::UtcNow -gt $deadline) {
            Dump-RelevantProcesses "timeout waiting for msedgewebview2.exe in $norm"
            throw "msedgewebview2.exe still holding $norm after ${timeoutSec}s"
        }
        Start-Sleep -Milliseconds 250
    }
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
function Get-AllUninstallRecords {
    $locations = @(
        @{ Label = 'HKCU64'; Base = $hkcuBase },
        @{ Label = 'HKCU32'; Base = $hkcuWowBase },
        @{ Label = 'HKLM64'; Base = $hklmBase },
        @{ Label = 'HKLM32'; Base = $hklmWowBase }
    )
    $out = [Collections.Generic.List[hashtable]]::new()
    foreach ($loc in $locations) {
        foreach ($e in @(Get-UninstallEntries $loc.Base)) {
            $out.Add(@{
                Hive            = $loc.Label
                KeyName         = $e.PSChildName
                DisplayName     = [string]$e.GetValue('DisplayName')
                InstallLocation = [string]$e.GetValue('InstallLocation')
                UninstallString = [string]$e.GetValue('UninstallString')
            })
        }
    }
    return $out.ToArray()
}
function Get-UserDataRecords {
    $out = [Collections.Generic.List[hashtable]]::new()
    $userDataRoot = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Installer\UserData'
    if (Test-Path -LiteralPath $userDataRoot) {
        foreach ($sidKey in @(Get-ChildItem -LiteralPath $userDataRoot -ErrorAction SilentlyContinue)) {
            $prods = Join-Path $sidKey.PSPath 'Products'
            if (-not (Test-Path -LiteralPath $prods)) { continue }
            foreach ($p in @(Get-ChildItem -LiteralPath $prods -ErrorAction SilentlyContinue)) {
                $props = Get-Item -LiteralPath (Join-Path $p.PSPath 'InstallProperties') -ErrorAction SilentlyContinue
                if ($props -and $props.GetValue('DisplayName') -eq 'ActaViva') {
                    $out.Add(@{
                        SID             = $sidKey.PSChildName
                        ProductHex      = $p.PSChildName
                        LocalPackage    = [string]$props.GetValue('LocalPackage')
                        InstallLocation = [string]$props.GetValue('InstallLocation')
                    })
                }
            }
        }
    }
    return $out.ToArray()
}
function Dump-AllUninstallEntries([string]$context) {
    $arp = @(Get-AllUninstallRecords)
    $ud = @(Get-UserDataRecords)
    $total = $arp.Count + $ud.Count
    if ($total -eq 0) {
        Write-Step "  [uninstall-dump $context] (none across HKCU64/HKCU32/HKLM64/HKLM32/UserData)"
        return
    }
    Write-Step "  [uninstall-dump $context] $total record(s):"
    foreach ($r in $arp) {
        Write-Step "    $($r.Hive)\$($r.KeyName) DisplayName='$($r.DisplayName)' InstallLocation='$($r.InstallLocation)' UninstallString='$($r.UninstallString)'"
    }
    foreach ($u in $ud) {
        Write-Step "    UserData\$($u.SID)\$($u.ProductHex) LocalPackage='$($u.LocalPackage)' InstallLocation='$($u.InstallLocation)'"
    }
}
function Test-UninstallStateRecords {
    param(
        [hashtable[]]$Arp,
        [hashtable[]]$UserData,
        [ValidateSet('ElevatedPerUser', 'PerMachine', 'None')][string]$Scope,
        [string]$ExpectedProductCode = '',
        [string]$CurrentUserSid = '',
        [string]$Context = ''
    )
    $arpList = @($Arp | Where-Object { $null -ne $_ })
    $udList = @($UserData | Where-Object { $null -ne $_ })
    $legacy = @($arpList | Where-Object { $_.KeyName -in @($oldId, $newId) })
    Assert-True ($legacy.Count -eq 0) "Legacy NSIS Uninstall entry still present ($Context): $(($legacy | ForEach-Object { "$($_.Hive)\$($_.KeyName)" }) -join ', ')"

    if ($Scope -eq 'None') {
        Assert-True ($arpList.Count -eq 0) "Expected 0 Uninstall entries ($Context), found $($arpList.Count)"
        $ownUd = @($udList | Where-Object { $_.SID -in @($CurrentUserSid, 'S-1-5-18') })
        Assert-True ($ownUd.Count -eq 0) "Expected 0 UserData entries for current user / LocalSystem ($Context), found $($ownUd.Count)"
        return ''
    }

    Assert-True ($arpList.Count -eq 1) "Expected exactly 1 Uninstall entry across all hives ($Context), found $($arpList.Count)"
    $entry = $arpList[0]
    Assert-True ($entry.KeyName -match '^\{[0-9A-Fa-f-]+\}$') "Expected GUID ProductCode in Uninstall ($Context), got '$($entry.KeyName)'"
    if ($ExpectedProductCode) {
        Assert-True ($entry.KeyName -ieq $ExpectedProductCode) "Expected ProductCode $ExpectedProductCode ($Context), got $($entry.KeyName)"
    }

    if ($Scope -eq 'ElevatedPerUser') {
        $userUd = @($udList | Where-Object { $_.SID -eq $CurrentUserSid })
        $sysUd = @($udList | Where-Object { $_.SID -eq 'S-1-5-18' })
        Assert-True ($userUd.Count -eq 1) "Expected 1 UserData record under current user SID $CurrentUserSid ($Context), found $($userUd.Count)"
        Assert-True ($sysUd.Count -eq 0) "Unexpected per-machine S-1-5-18 UserData record during per-user install ($Context)"
    } elseif ($Scope -eq 'PerMachine') {
        Assert-True ($entry.Hive -eq 'HKLM64') "Expected per-machine Uninstall entry in HKLM64 ($Context), got $($entry.Hive)"
        $sysUd = @($udList | Where-Object { $_.SID -eq 'S-1-5-18' })
        $userUd = @($udList | Where-Object { $_.SID -eq $CurrentUserSid })
        Assert-True ($sysUd.Count -eq 1) "Expected 1 UserData record under S-1-5-18 ($Context), found $($sysUd.Count)"
        Assert-True ($userUd.Count -eq 0) "Unexpected per-user UserData record under $CurrentUserSid during per-machine install ($Context)"
    }
    return $entry.KeyName
}
# Windows Installer's RegisterProduct writes ARP Uninstall keys for per-user MSIs
# to HKLM64 (with UserData under the installing user's SID rather than S-1-5-18)
# for both elevated and non-admin per-user installs on Windows Server / Windows 10+.
# Elevated per-user assertions verify total ARP count == 1 across all 4 hives, valid
# ProductCode, UserData under $currentSid (not S-1-5-18), and absence of legacy NSIS
# keys. Group 1 (non-admin) additionally verifies per-user context via MsiEnumProductsEx
# and cross-account isolation from the administrator account.
function Assert-UninstallState {
    param(
        [ValidateSet('ElevatedPerUser', 'PerMachine', 'None')][string]$Scope,
        [string]$ExpectedProductCode = '',
        [string]$Context = ''
    )
    Dump-AllUninstallEntries $Context
    $arp = @(Get-AllUninstallRecords)
    $ud = @(Get-UserDataRecords)
    return Test-UninstallStateRecords -Arp $arp -UserData $ud -Scope $Scope -ExpectedProductCode $ExpectedProductCode -CurrentUserSid $currentSid -Context $Context
}
function Assert-MsiLogHasRollback([string]$logPath, [string]$context, [bool]$requireInstallFiles) {
    Assert-True (Test-Path -LiteralPath $logPath) "Missing MSI log at $logPath ($context)"
    if ($requireInstallFiles) {
        $sawExecInstall = Select-String -LiteralPath $logPath -Pattern 'Executing op: ActionStart\(Name=InstallFiles' -Quiet
        $sawFileCopy = Select-String -LiteralPath $logPath -Pattern 'Executing op: FileCopy\(' -Quiet
        Assert-True ($sawExecInstall -and $sawFileCopy) "MSI log $logPath did not execute deferred InstallFiles FileCopy ($context; sawExecInstall=$sawExecInstall sawFileCopy=$sawFileCopy)"
    }
    $sawRollback = Select-String -LiteralPath $logPath -Pattern 'Executing op: ActionStart\(Name=Rollback|Rolling back action:|Action: Rollback' -Quiet
    Assert-True $sawRollback "MSI log $logPath did not record actual rollback execution ($context)"
}
function Format-MsiArguments([string]$action, [string]$msi, [string]$extra, [string]$logFile) {
    Assert-True (-not [string]::IsNullOrWhiteSpace($action)) 'Format-MsiArguments requires non-empty action'
    Assert-True (-not [string]::IsNullOrWhiteSpace($msi)) 'Format-MsiArguments requires non-empty msi path'
    Assert-True (-not [string]::IsNullOrWhiteSpace($logFile)) 'Format-MsiArguments requires non-empty log path'
    $parts = @($action, "`"$msi`"")
    if (-not [string]::IsNullOrWhiteSpace($extra)) { $parts += $extra }
    $parts += @('/qn', '/norestart', '/l*v', "`"$logFile`"")
    return ($parts -join ' ')
}
function Invoke-Proc($file, $arguments, $step, [int[]]$expected = @(0), [int]$timeoutSec = 120) {
    if ($file -ieq 'msiexec.exe') {
        Assert-True (-not [string]::IsNullOrWhiteSpace([string]$arguments)) "$step received empty arguments for msiexec.exe"
    }
    Write-Step "$step : $file $arguments"
    $info = [Diagnostics.ProcessStartInfo]::new($file, $arguments)
    $info.UseShellExecute = $false
    $p = [Diagnostics.Process]::Start($info)
    try {
        if (-not $p.WaitForExit($timeoutSec * 1000)) {
            Dump-RelevantProcesses "timeout on $step (${timeoutSec}s)"
            $p.Kill($true)
            throw "$step timed out after ${timeoutSec}s"
        }
        Write-Step "  exit=$($p.ExitCode) expected=$($expected -join ',')"
        Assert-True ($p.ExitCode -in $expected) "$step exited $($p.ExitCode)"
        return $p.ExitCode
    } finally { $p.Dispose() }
}
function Invoke-Msi([string]$action, [string]$msi, [string]$extra, [string]$step, [int[]]$expected = @(0), [int]$timeoutSec = 120) {
    $logFile = Join-Path $logs (($step -replace '[^a-zA-Z0-9_-]', '_') + '.msi.log')
    $script:LastMsiLog = $logFile
    $argStr = Format-MsiArguments $action $msi $extra $logFile
    return Invoke-Proc 'msiexec.exe' $argStr $step $expected $timeoutSec
}
function Start-GuiWithFileLogs([string]$exe, [string]$homeDir, [string]$vpDir, [string]$roamingAppData, [string]$outFile, [string]$errFile) {
    $origHome = $env:ACTAVIVA_HOME
    $origVP = $env:ACTAVIVA_VOICEPRINTS
    $origAppData = $env:APPDATA
    try {
        if ($homeDir) { $env:ACTAVIVA_HOME = $homeDir } else { Remove-Item Env:ACTAVIVA_HOME -ErrorAction SilentlyContinue }
        if ($vpDir) { $env:ACTAVIVA_VOICEPRINTS = $vpDir } else { Remove-Item Env:ACTAVIVA_VOICEPRINTS -ErrorAction SilentlyContinue }
        if ($roamingAppData) { $env:APPDATA = $roamingAppData }
        return Start-Process -FilePath $exe -RedirectStandardOutput $outFile -RedirectStandardError $errFile -PassThru
    } finally {
        if ($null -ne $origHome) { $env:ACTAVIVA_HOME = $origHome } else { Remove-Item Env:ACTAVIVA_HOME -ErrorAction SilentlyContinue }
        if ($null -ne $origVP) { $env:ACTAVIVA_VOICEPRINTS = $origVP } else { Remove-Item Env:ACTAVIVA_VOICEPRINTS -ErrorAction SilentlyContinue }
        if ($null -ne $origAppData) { $env:APPDATA = $origAppData } else { Remove-Item Env:APPDATA -ErrorAction SilentlyContinue }
    }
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
            if ([DateTime]::UtcNow -gt $deadline) {
                Dump-RelevantProcesses "GUI startup timeout for $exe"
                throw "GUI or queue did not start within 60s for $exe"
            }
        } until ($app.MainWindowHandle -ne [IntPtr]::Zero -and (Test-Path -LiteralPath $lockPath))

        if ($expectRender) {
            $logPath = if ($homeDir) { "$roamingAppData\ActaViva\logs\actaviva.log" } else { Join-Path (Split-Path $exe -Parent) 'data\logs\actaviva.log' }
            $pattern = "window: page rendered pid=$($app.Id)$"
            while (-not ((Test-Path -LiteralPath $logPath) -and (Select-String -LiteralPath $logPath -Pattern $pattern -Quiet))) {
                if ($app.HasExited -or [DateTime]::UtcNow -gt $deadline) {
                    Dump-RelevantProcesses "page render timeout for $exe"
                    throw "No rendered page within 60s in $logPath"
                }
                Start-Sleep -Milliseconds 200
            }
        }
        Start-Sleep -Seconds 1
        $closed = $app.CloseMainWindow() -and $app.WaitForExit(30000)
        if (-not $closed) {
            Dump-RelevantProcesses "GUI close timeout for $exe"
            throw "Window did not close within 30s for $exe"
        }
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
                $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList "/x $keyName /qn /norestart /l*v `"$resetLog`"" -PassThru -ErrorAction SilentlyContinue
                if ($p) {
                    if (-not $p.WaitForExit(90000)) {
                        Dump-RelevantProcesses "reset($reason) msiexec /x $keyName timeout"
                        try { $p.Kill($true) } catch {}
                        Write-Step "  reset($reason): msiexec /x $keyName TIMED OUT after 90s"
                    } else {
                        Write-Step "  reset($reason): msiexec /x $keyName exit=$($p.ExitCode)"
                    }
                    $p.Dispose()
                }
            } else {
                $uninst = [string]$entry.GetValue('UninstallString')
                if ($uninst) {
                    $cleanPath = $uninst.Trim().Trim('"')
                    if (Test-Path -LiteralPath $cleanPath) {
                        $p = Start-Process -FilePath $cleanPath -ArgumentList '/S' -PassThru -ErrorAction SilentlyContinue
                        if ($p) {
                            if (-not $p.WaitForExit(60000)) {
                                Dump-RelevantProcesses "reset($reason) $cleanPath /S timeout"
                                try { $p.Kill($true) } catch {}
                                Write-Step "  reset($reason): $cleanPath /S TIMED OUT after 60s"
                            } else {
                                Start-Sleep -Seconds 1
                                Write-Step "  reset($reason): $cleanPath /S exit=$($p.ExitCode)"
                            }
                            $p.Dispose()
                        }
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
    if ([DateTime]::UtcNow -gt $script:SuiteDeadline) {
        Write-Step "=== GROUP SKIP (suite deadline reached): $name ==="
        $script:GroupResults.Add(@{ Name = $name; Status = 'FAIL'; Error = 'suite 15-minute deadline exceeded before group started' })
        return
    }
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
                [IO.File]::AppendAllText($summaryPath, "  [msi.log] $($m.Line)`r`n", $utf8NoBom)
            }
        }
        $script:GroupResults.Add(@{ Name = $name; Status = 'FAIL'; Error = $errText })
    } finally {
        Reset-ActaVivaInstallState "after-$name"
    }
}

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

function Invoke-PureHelperSelfTests {
    Write-Step '=== SELF-TEST: Pure helper verification ==='

    # 1. Verify List.ToArray() pipeline return semantics (empty must count as 0, never 1).
    $emitList = {
        param([int]$n)
        $list = [Collections.Generic.List[hashtable]]::new()
        for ($i = 0; $i -lt $n; $i++) { $list.Add(@{ Index = $i }) }
        return $list.ToArray()
    }
    Assert-True (@(& $emitList 0).Count -eq 0) 'SelfTest: empty list return must have Count == 0'
    Assert-True (@(& $emitList 1).Count -eq 1) 'SelfTest: 1-item list return must have Count == 1'
    Assert-True (@(& $emitList 2).Count -eq 2) 'SelfTest: 2-item list return must have Count == 2'
    if ($SelfTest) {
        Assert-True (@(Get-AllUninstallRecords).Count -eq 0) 'SelfTest: Get-AllUninstallRecords on empty hives must have Count == 0'
        Assert-True (@(Get-UserDataRecords).Count -eq 0) 'SelfTest: Get-UserDataRecords on empty hives must have Count == 0'
    }

    # 2. Verify Test-UninstallStateRecords across None / ElevatedPerUser / PerMachine / error cases.
    $sid = 'S-1-5-21-1000-2000-3000-500'
    $guid1 = '{7CB35F3B-E7E3-49B5-B928-742ABCF053CD}'
    $guid2 = '{A48641E3-FB96-4352-B962-D4F951971DF7}'
    $emptyArp = @()
    $emptyUd = @()
    $noneRes = Test-UninstallStateRecords -Arp $emptyArp -UserData $emptyUd -Scope None -CurrentUserSid $sid -Context 'selftest-none'
    Assert-True ($noneRes -eq '') 'SelfTest: Scope=None should return empty string'

    $elevArp = @(@{ Hive = 'HKLM64'; KeyName = $guid1; DisplayName = 'ActaViva' })
    $userUd = @(@{ SID = $sid; ProductHex = 'HEX1' })
    $sysUd = @(@{ SID = 'S-1-5-18'; ProductHex = 'HEX1' })
    $gotCode = Test-UninstallStateRecords -Arp $elevArp -UserData $userUd -Scope ElevatedPerUser -ExpectedProductCode $guid1 -CurrentUserSid $sid -Context 'selftest-elev-user'
    Assert-True ($gotCode -eq $guid1) 'SelfTest: ElevatedPerUser returned wrong ProductCode'
    $gotMachine = Test-UninstallStateRecords -Arp $elevArp -UserData $sysUd -Scope PerMachine -ExpectedProductCode $guid1 -CurrentUserSid $sid -Context 'selftest-machine'
    Assert-True ($gotMachine -eq $guid1) 'SelfTest: PerMachine returned wrong ProductCode'

    $expectThrow = {
        param([string]$label, [scriptblock]$block)
        $threw = $false
        $script:ExpectingFailure = $true
        try { & $block | Out-Null } catch { $threw = $true } finally { $script:ExpectingFailure = $false }
        Assert-True $threw "SelfTest expected failure for: $label"
    }
    & $expectThrow 'ElevatedPerUser with empty list' { Test-UninstallStateRecords -Arp @() -UserData @() -Scope ElevatedPerUser -CurrentUserSid $sid -Context 'selftest-empty-elev' }
    & $expectThrow 'None with leftover entry' { Test-UninstallStateRecords -Arp $elevArp -UserData $userUd -Scope None -CurrentUserSid $sid -Context 'selftest-nonempty-none' }
    & $expectThrow 'ElevatedPerUser with S-1-5-18 UserData' { Test-UninstallStateRecords -Arp $elevArp -UserData $sysUd -Scope ElevatedPerUser -CurrentUserSid $sid -Context 'selftest-wrong-sid' }
    & $expectThrow 'PerMachine with HKCU64 entry' { Test-UninstallStateRecords -Arp @(@{ Hive = 'HKCU64'; KeyName = $guid1 }) -UserData $sysUd -Scope PerMachine -CurrentUserSid $sid -Context 'selftest-wrong-hive' }
    & $expectThrow 'Duplicate entries across hives' { Test-UninstallStateRecords -Arp @(@{ Hive = 'HKLM64'; KeyName = $guid1 }, @{ Hive = 'HKCU64'; KeyName = $guid2 }) -UserData $userUd -Scope ElevatedPerUser -CurrentUserSid $sid -Context 'selftest-dup' }
    & $expectThrow 'Legacy dev.actaviva.app key present' { Test-UninstallStateRecords -Arp @(@{ Hive = 'HKCU64'; KeyName = $oldId }) -UserData @() -Scope None -CurrentUserSid $sid -Context 'selftest-legacy' }

    # 3. Verify Format-MsiArguments and non-empty guards.
    $fmt = Format-MsiArguments '/i' 'C:\tmp\Acta Viva.msi' 'ALLUSERS=1' 'C:\logs\t.msi.log'
    Assert-True ($fmt -eq '/i "C:\tmp\Acta Viva.msi" ALLUSERS=1 /qn /norestart /l*v "C:\logs\t.msi.log"') "SelfTest: unexpected MSI args: $fmt"
    $fmtNoExtra = Format-MsiArguments '/x' 'C:\tmp\a.msi' '' 'C:\logs\u.msi.log'
    Assert-True ($fmtNoExtra -eq '/x "C:\tmp\a.msi" /qn /norestart /l*v "C:\logs\u.msi.log"') "SelfTest: unexpected MSI args without extra: $fmtNoExtra"
    & $expectThrow 'Format-MsiArguments empty action' { Format-MsiArguments '' 'a.msi' '' 'a.log' }
    & $expectThrow 'Format-MsiArguments empty msi' { Format-MsiArguments '/i' '' '' 'a.log' }

    # 4. Verify Assert-MsiLogHasRollback rejects script-gen-only cancels and accepts real rollbacks.
    $rbDir = Join-Path $logs 'selftest-logs'
    New-Item -ItemType Directory -Path $rbDir -Force | Out-Null
    $scriptGenOnly = Join-Path $rbDir 'scriptgen-only.log'
    [IO.File]::WriteAllText($scriptGenOnly, "Doing action: InstallFiles`r`nExecuting op: RollbackInfo(,CleanupAction=RollbackCleanup)`r`n", $utf8NoBom)
    & $expectThrow 'Rollback check rejects script-gen-only cancel' { Assert-MsiLogHasRollback $scriptGenOnly 'selftest-scriptgen' $true }

    $noRollback = Join-Path $rbDir 'no-rollback.log'
    [IO.File]::WriteAllText($noRollback, "Executing op: ActionStart(Name=InstallFiles,Description=Copying)`r`nExecuting op: FileCopy(SourceName=ActaViva.exe)`r`n", $utf8NoBom)
    & $expectThrow 'Rollback check rejects install without rollback' { Assert-MsiLogHasRollback $noRollback 'selftest-norollback' $true }

    $realRollback = Join-Path $rbDir 'real-rollback.log'
    [IO.File]::WriteAllText($realRollback, "Executing op: ActionStart(Name=InstallFiles,Description=Copying)`r`nExecuting op: FileCopy(SourceName=ActaViva.exe)`r`nExecuting op: ActionStart(Name=Rollback,Description=Rolling back)`r`n", $utf8NoBom)
    Assert-MsiLogHasRollback $realRollback 'selftest-realrollback' $true

    # 5. Verify embedded scripts & source guards using PowerShell's real parser.
    $selfText = Get-Content -LiteralPath $PSCommandPath -Raw
    Assert-True ($selfText -notmatch 'return\s+,') 'SelfTest: forbidden unary-comma return found in script'
    Assert-True ($selfText -notmatch 'function\s+[^\r\n]*\[string\]\$args\b') 'SelfTest: forbidden $args parameter name found in script'
    foreach ($marker in '$childScript', '$cancelScript') {
        $rx = [regex]::Escape($marker) + "\s*=\s*@'\r?\n([\s\S]*?)\r?\n'@"
        $m = [regex]::Match($selfText, $rx)
        Assert-True $m.Success "SelfTest: could not extract embedded $marker"
        $parseErrs = $null
        [void][System.Management.Automation.Language.Parser]::ParseInput($m.Groups[1].Value, [ref]$null, [ref]$parseErrs)
        Assert-True ($parseErrs.Count -eq 0) "SelfTest: parse errors in embedded ${marker}: $($parseErrs -join '; ')"
    }

    # 6. Verify Write-Step flushes directly to summary.log.
    $summaryContent = Read-TextShared $summaryPath
    Assert-True ($summaryContent -match 'SELF-TEST: Pure helper verification') 'SelfTest: summary.log did not flush immediately'
    Write-Step '=== SELF-TEST PASS ==='
}

New-Item -ItemType Directory -Path $root -Force | Out-Null
Invoke-PureHelperSelfTests
if ($SelfTest) {
    Remove-Item -LiteralPath $root -Recurse -Force -ErrorAction SilentlyContinue
    exit 0
}

# Seed an unrelated third-party startup entry to verify MSI uninstall only
# removes ActaViva's own Run / StartupApproved values and never touches others.
foreach ($p in "$hkcuBase\Run", "$hkcuBase\Explorer\StartupApproved\Run") {
    if (-not (Test-Path $p)) { New-Item $p -Force | Out-Null }
}
New-ItemProperty "$hkcuBase\Run" -Name $otherAppName -PropertyType String -Value $otherAppCmd -Force | Out-Null
New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $otherAppName -PropertyType Binary -Value $otherAppFlag -Force | Out-Null

try {
    Reset-ActaVivaInstallState 'initial'

    # 1. NON-ADMINISTRATOR STANDARD USER (RUN FIRST):
    #    1a. Fresh per-user install verified via MsiEnumProductsEx (per-user context,
    #        actaviva_std SID), 4-hive total ARP == 1, UserData under actaviva_std SID,
    #        and cross-account isolation verified from the administrator account
    #    1b. Disk-write failure rollback during 0.8.4 takeover (non-elevated NTFS Deny enforced)
    #    1c. 0.8.4 EXE -> 0.9.1 MSI in-place takeover & uninstall
    #    Each independent sub-item continues on failure so one run reports all results.
    Invoke-TestGroup '1_NonAdmin_PerUser_Install_Takeover_And_DiskRollback' {
        $stdUser = 'actaviva_std'
        $stdPass = 'AvTest!9xK2#mQ7p'
        $stageDir = 'C:\Users\Public\actaviva-nonadmin'
        if (Test-Path -LiteralPath $stageDir) { Remove-Item -LiteralPath $stageDir -Recurse -Force }
        New-Item -ItemType Directory -Path "$stageDir\logs" -Force | Out-Null
        Copy-Item -LiteralPath $CandidateMSI -Destination "$stageDir\ActaViva.msi" -Force
        Copy-Item -LiteralPath $Previous084Exe -Destination "$stageDir\setup-0.8.4.exe" -Force

        & net user $stdUser /delete 2>$null | Out-Null
        & net user $stdUser $stdPass /add /y | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "net user add $stdUser failed ($LASTEXITCODE)" }
        $stdSid = (New-Object Security.Principal.NTAccount($stdUser)).Translate([Security.Principal.SecurityIdentifier]).Value
        & icacls $stageDir /grant "${stdUser}:(OI)(CI)F" /T /Q | Out-Null
        Start-Service -Name 'seclogon' -ErrorAction SilentlyContinue

        $childScript = @'
param([ValidateSet('Install1a', 'RemainingChecks')][string]$Phase = 'Install1a')
$ErrorActionPreference = 'Stop'
$stage = 'C:\Users\Public\actaviva-nonadmin'
$logDir = "$stage\logs"
$childLog = "$logDir\nonadmin-child.log"
$utf8NoBom = [Text.UTF8Encoding]::new($false)
$msi = "$stage\ActaViva.msi"
$exe084 = "$stage\setup-0.8.4.exe"
$oldId = 'dev.actaviva.app'
$newId = 'moe.kiwi.actaviva'
$hkcuBase = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
$hkcuWowBase = 'HKCU:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'
$hklmBase = 'HKLM:\Software\Microsoft\Windows\CurrentVersion'
$hklmWowBase = 'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion'
$userDir = Join-Path $env:LOCALAPPDATA 'Programs\ActaViva'
$machineDir = Join-Path $env:ProgramFiles 'ActaViva'
$userPrograms = [Environment]::GetFolderPath('Programs')
$commonPrograms = [Environment]::GetFolderPath('CommonPrograms')
$shell = New-Object -ComObject WScript.Shell

Add-Type -TypeDefinition @"
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public sealed class MsiProductRecord {
    public string ProductCode;
    public uint Context;
    public string Sid;
    public string ProductName;
}

public static class MsiScopeHelper {
    public const uint MSIINSTALLCONTEXT_USERMANAGED   = 1;
    public const uint MSIINSTALLCONTEXT_USERUNMANAGED = 2;
    public const uint MSIINSTALLCONTEXT_MACHINE       = 4;
    public const uint MSIINSTALLCONTEXT_ALL           = 7;

    [DllImport("msi.dll", CharSet = CharSet.Unicode)]
    private static extern uint MsiEnumProductsEx(
        string szProductCode,
        string szUserSid,
        uint dwContext,
        uint dwIndex,
        StringBuilder szInstalledProductCode,
        out uint pdwInstalledContext,
        StringBuilder szSid,
        ref uint pcchSid);

    [DllImport("msi.dll", CharSet = CharSet.Unicode)]
    private static extern uint MsiGetProductInfoEx(
        string szProductCode,
        string szUserSid,
        uint dwContext,
        string szProperty,
        StringBuilder szValue,
        ref uint pcchValue);

    public static MsiProductRecord[] FindActaVivaProducts() {
        var list = new List<MsiProductRecord>();
        for (uint idx = 0; ; idx++) {
            var codeBuf = new StringBuilder(64);
            var sidBuf = new StringBuilder(256);
            uint sidLen = (uint)sidBuf.Capacity;
            uint ctx = 0;
            uint rc = MsiEnumProductsEx(null, null, MSIINSTALLCONTEXT_ALL, idx, codeBuf, out ctx, sidBuf, ref sidLen);
            if (rc == 259) break; // ERROR_NO_MORE_ITEMS
            if (rc != 0) throw new InvalidOperationException("MsiEnumProductsEx failed with error " + rc);
            string code = codeBuf.ToString();
            string sid = sidBuf.ToString();
            string querySid = (ctx == MSIINSTALLCONTEXT_MACHINE) ? null : sid;
            string name = "";
            foreach (string prop in new[] { "InstalledProductName", "ProductName" }) {
                var nameBuf = new StringBuilder(256);
                uint nameLen = (uint)nameBuf.Capacity;
                uint nrc = MsiGetProductInfoEx(code, querySid, ctx, prop, nameBuf, ref nameLen);
                if (nrc == 0 && nameBuf.Length > 0) {
                    name = nameBuf.ToString();
                    break;
                }
            }
            if (string.Equals(name, "ActaViva", StringComparison.OrdinalIgnoreCase)) {
                list.Add(new MsiProductRecord {
                    ProductCode = code,
                    Context = ctx,
                    Sid = sid,
                    ProductName = name
                });
            }
        }
        return list.ToArray();
    }
}
"@

function Log-Child([string]$msg) {
    $line = "[$([DateTime]::UtcNow.ToString('HH:mm:ss'))] [nonadmin] $msg"
    Write-Host $line
    [IO.File]::AppendAllText($childLog, $line + "`r`n", $utf8NoBom)
}
function Get-Entries($base) {
    Get-ChildItem -LiteralPath "$base\Uninstall" -ErrorAction SilentlyContinue | Where-Object {
        $_.PSChildName -in @($oldId, $newId) -or $_.GetValue('DisplayName') -eq 'ActaViva'
    }
}
function Get-AllArpEntries {
    $list = [Collections.Generic.List[hashtable]]::new()
    foreach ($pair in @(@('HKCU64', $hkcuBase), @('HKCU32', $hkcuWowBase), @('HKLM64', $hklmBase), @('HKLM32', $hklmWowBase))) {
        foreach ($e in @(Get-Entries $pair[1])) {
            $list.Add(@{
                Hive            = $pair[0]
                KeyName         = $e.PSChildName
                DisplayName     = [string]$e.GetValue('DisplayName')
                InstallLocation = [string]$e.GetValue('InstallLocation')
            })
        }
    }
    return $list.ToArray()
}
function Get-ChildUserDataEntries {
    $list = [Collections.Generic.List[hashtable]]::new()
    $udRoot = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Installer\UserData'
    if (Test-Path -LiteralPath $udRoot) {
        foreach ($sidKey in @(Get-ChildItem -LiteralPath $udRoot -ErrorAction SilentlyContinue)) {
            $prods = Join-Path $sidKey.PSPath 'Products'
            if (-not (Test-Path -LiteralPath $prods)) { continue }
            foreach ($p in @(Get-ChildItem -LiteralPath $prods -ErrorAction SilentlyContinue)) {
                $props = Get-Item -LiteralPath (Join-Path $p.PSPath 'InstallProperties') -ErrorAction SilentlyContinue
                if ($props -and $props.GetValue('DisplayName') -eq 'ActaViva') {
                    $list.Add(@{ SID = $sidKey.PSChildName; ProductHex = $p.PSChildName })
                }
            }
        }
    }
    return $list.ToArray()
}
function Dump-NonAdminState($tag) {
    $msiProds = @([MsiScopeHelper]::FindActaVivaProducts())
    $arp = @(Get-AllArpEntries)
    $ud = @(Get-ChildUserDataEntries)
    Log-Child "[$tag] MsiEnumProductsEx=$($msiProds.Count) ARP=$($arp.Count) UserData=$($ud.Count)"
    foreach ($mp in $msiProds) {
        Log-Child "  [MsiEnumProductsEx] code=$($mp.ProductCode) ctx=$($mp.Context) sid='$($mp.Sid)' name='$($mp.ProductName)'"
    }
    foreach ($a in $arp) {
        Log-Child "  [ARP] $($a.Hive)\$($a.KeyName) DisplayName='$($a.DisplayName)' InstallLocation='$($a.InstallLocation)'"
    }
    foreach ($u in $ud) {
        Log-Child "  [UserData] $($u.SID)\$($u.ProductHex)"
    }
}
function Assert-NonAdminInstalled([string]$tag, [string]$userSid) {
    Dump-NonAdminState $tag
    $msiProds = @([MsiScopeHelper]::FindActaVivaProducts())
    if ($msiProds.Count -ne 1) { throw "Expected 1 ActaViva product from MsiEnumProductsEx ($tag), found $($msiProds.Count)" }
    $mp = $msiProds[0]
    if ($mp.Context -notin @(1, 2)) { throw "Expected per-user MSI context (1 or 2) ($tag), got $($mp.Context)" }
    if ($mp.Sid -ne $userSid) { throw "Expected MsiEnumProductsEx SID '$userSid' ($tag), got '$($mp.Sid)'" }
    if ($mp.ProductCode -notmatch '^\{[0-9A-Fa-f-]+\}$') { throw "Unexpected ProductCode '$($mp.ProductCode)' ($tag)" }

    $arp = @(Get-AllArpEntries)
    $legacy = @($arp | Where-Object { $_.KeyName -in @($oldId, $newId) })
    if ($legacy.Count -ne 0) { throw "Legacy NSIS Uninstall entry remained ($tag): $(($legacy | ForEach-Object { "$($_.Hive)\$($_.KeyName)" }) -join ', ')" }
    if ($arp.Count -ne 1) { throw "Expected total ARP Uninstall count == 1 across all 4 hives ($tag), found $($arp.Count)" }
    if ($arp[0].KeyName -ine $mp.ProductCode) { throw "ARP key '$($arp[0].KeyName)' != MsiEnumProductsEx ProductCode '$($mp.ProductCode)' ($tag)" }

    $ud = @(Get-ChildUserDataEntries)
    $ownUd = @($ud | Where-Object { $_.SID -eq $userSid })
    $sysUd = @($ud | Where-Object { $_.SID -eq 'S-1-5-18' })
    if ($ownUd.Count -ne 1) { throw "Expected 1 UserData record under $userSid ($tag), found $($ownUd.Count)" }
    if ($sysUd.Count -ne 0) { throw "Unexpected per-machine S-1-5-18 UserData record ($tag)" }

    if (-not (Test-Path -LiteralPath "$userDir\ActaViva.exe")) { throw "Non-admin exe missing in $userDir ($tag)" }
    if (-not (Test-Path -LiteralPath "$userDir\.msi-managed")) { throw "Non-admin .msi-managed missing in $userDir ($tag)" }
    if (Test-Path -LiteralPath "$machineDir\ActaViva.exe") { throw "Per-machine Program Files exe unexpectedly present ($tag)" }

    $links = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
    if ($links.Count -ne 1 -or $shell.CreateShortcut($links[0].FullName).TargetPath -ne "$userDir\ActaViva.exe") {
        throw "Non-admin Start Menu shortcut mismatch ($tag, count=$($links.Count))"
    }
    $commonLinks = @(Get-ChildItem -LiteralPath $commonPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
    if ($commonLinks.Count -ne 0) { throw "Unexpected CommonPrograms shortcut during non-admin install ($tag, count=$($commonLinks.Count))" }
}
function Assert-NonAdminUninstalled([string]$tag, [string]$userSid) {
    Dump-NonAdminState $tag
    $msiProds = @([MsiScopeHelper]::FindActaVivaProducts())
    if ($msiProds.Count -ne 0) { throw "Expected 0 ActaViva products from MsiEnumProductsEx after uninstall ($tag), found $($msiProds.Count)" }
    $arp = @(Get-AllArpEntries)
    if ($arp.Count -ne 0) { throw "Expected 0 ARP Uninstall entries across all 4 hives after uninstall ($tag), found $($arp.Count)" }
    $ud = @(Get-ChildUserDataEntries)
    $ownUd = @($ud | Where-Object { $_.SID -in @($userSid, 'S-1-5-18') })
    if ($ownUd.Count -ne 0) { throw "Expected 0 UserData records under $userSid / S-1-5-18 after uninstall ($tag), found $($ownUd.Count)" }
    if (Test-Path -LiteralPath "$userDir\ActaViva.exe") { throw "Non-admin exe remained after uninstall ($tag)" }
    if (@(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -ne 0) {
        throw "Non-admin Start Menu shortcut remained after uninstall ($tag)"
    }
}
function Run-WaitProc([string]$file, [string]$arguments, [string]$step, [int[]]$expect = @(0), [int]$timeoutSec = 120) {
    if ([string]::IsNullOrWhiteSpace($arguments)) { throw "$step received empty arguments for $file" }
    Log-Child "$step : $file $arguments"
    $p = Start-Process -FilePath $file -ArgumentList $arguments -PassThru
    try {
        if (-not $p.WaitForExit($timeoutSec * 1000)) {
            try { $p.Kill($true) } catch {}
            throw "$step timed out after ${timeoutSec}s"
        }
        Log-Child "  $step exit=$($p.ExitCode) expected=$($expect -join ',')"
        if ($p.ExitCode -notin $expect) { throw "$step exited $($p.ExitCode)" }
        return $p.ExitCode
    } finally { $p.Dispose() }
}
function Run-Msi($act, $step, [int[]]$expect = @(0)) {
    if ([string]::IsNullOrWhiteSpace($act) -or [string]::IsNullOrWhiteSpace($msi)) { throw "Run-Msi missing action or msi path ($step)" }
    $lf = "$logDir\$step.msi.log"
    $msiArgs = "$act `"$msi`" /qn /norestart /l*v `"$lf`""
    $null = Run-WaitProc 'msiexec.exe' $msiArgs $step $expect 120
    return $lf
}
function Reset-NonAdminState([string]$reason) {
    foreach ($mp in @([MsiScopeHelper]::FindActaVivaProducts())) {
        $rl = "$logDir\NonAdmin_Reset_$reason.msi.log"
        $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList "/x $($mp.ProductCode) /qn /norestart /l*v `"$rl`"" -PassThru -ErrorAction SilentlyContinue
        if ($p) {
            if (-not $p.WaitForExit(90000)) { try { $p.Kill($true) } catch {} }
            $p.Dispose()
        }
    }
    if (Test-Path -LiteralPath "$userDir\Uninstall.exe") {
        $p = Start-Process -FilePath "$userDir\Uninstall.exe" -ArgumentList '/S' -PassThru -ErrorAction SilentlyContinue
        if ($p) {
            if (-not $p.WaitForExit(60000)) { try { $p.Kill($true) } catch {} }
            $p.Dispose()
            Start-Sleep -Seconds 1
        }
    }
    Remove-Item -LiteralPath "$hkcuBase\Uninstall\$oldId" -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath "$hkcuBase\Uninstall\$newId" -Recurse -Force -ErrorAction SilentlyContinue
    Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File -ErrorAction SilentlyContinue |
        Remove-Item -Force -ErrorAction SilentlyContinue
    $userDesktop = [Environment]::GetFolderPath('DesktopDirectory')
    Remove-Item -LiteralPath (Join-Path $userDesktop 'ActaViva.lnk') -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $userDir) { Remove-Item -LiteralPath $userDir -Recurse -Force -ErrorAction SilentlyContinue }
}

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]$identity
$isAdmin = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
$userSid = $identity.User.Value
Log-Child "phase=$Phase whoami=$(whoami) sid=$userSid isAdmin=$isAdmin LOCALAPPDATA=$env:LOCALAPPDATA"
if ($isAdmin) { throw 'Expected non-administrator user' }

if ($Phase -eq 'Install1a') {
    $freshLog = Run-Msi '/i' 'NonAdmin_Fresh_Install'
    $privMatch = Select-String -LiteralPath $freshLog -Pattern 'Property\(S\): Privileged = 1' -Quiet
    Log-Child "Privileged=1 in fresh log: $privMatch"
    if ($privMatch) { throw 'Non-admin install unexpectedly ran with Privileged=1' }
    Assert-NonAdminInstalled '1a-fresh-install' $userSid
    Log-Child 'PASS: 1a-install Non-admin fresh per-user install (left installed for admin isolation check)'
    exit 0
}

# Phase RemainingChecks: run independent sub-items (1a-uninstall, 1b-disk-rollback, 1c-takeover)
# so every sub-item reports its own PASS/FAIL in a single run.
$subResults = [Collections.Generic.List[hashtable]]::new()
function Run-SubItem([string]$name, [scriptblock]$body) {
    Log-Child "--- SUB-ITEM START: $name ---"
    try {
        & $body
        Log-Child "--- SUB-ITEM PASS: $name ---"
        $subResults.Add(@{ Name = $name; Status = 'PASS'; Error = '' })
    } catch {
        $err = "line=$($_.InvocationInfo.ScriptLineNumber): $($_.Exception.Message)"
        Log-Child "--- SUB-ITEM FAIL: $name ($err) ---"
        $subResults.Add(@{ Name = $name; Status = 'FAIL'; Error = $err })
    }
}

# 1a-uninstall: uninstall the fresh 1a install and confirm complete removal
Run-SubItem '1a_Fresh_Uninstall' {
    $null = Run-Msi '/x' 'NonAdmin_Fresh_Uninstall'
    Assert-NonAdminUninstalled '1a-fresh-uninstall' $userSid
}
Reset-NonAdminState 'after-1a'

# 1b. Non-admin disk-write failure rollback during 0.8.4 takeover
# Non-admin user lacks SeRestorePrivilege, so NTFS Deny Write,Delete on ActaViva.exe
# plus Deny DeleteSubdirectoriesAndFiles on $userDir (preventing NTFS rename/delete
# via parent directory) deterministically fails InstallFiles while RemoveFiles still
# deletes Uninstall.exe and .mygo-files (which keep Allow FullControl), forcing a
# real Windows Installer rollback.
Run-SubItem '1b_DiskWrite_Rollback' {
    $null = Run-WaitProc $exe084 '/S' 'NonAdmin_Install_084_For_Rollback' @(0) 120
    $exePath = "$userDir\ActaViva.exe"
    $oldExeHash = (Get-FileHash $exePath).Hash
    $oldUninstHash = (Get-FileHash "$userDir\Uninstall.exe").Hash
    if (-not (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId")) { throw 'Non-admin 0.8.4 NSIS Uninstall key missing' }
    $libDir1b = Join-Path $env:APPDATA 'ActaViva'
    New-Item -ItemType Directory -Path $libDir1b -Force | Out-Null
    $probe1b = Join-Path $libDir1b 'probe-1b.txt'
    [IO.File]::WriteAllText($probe1b, 'nonadmin-1b-library-ok', $utf8NoBom)

    $everyoneSid = [Security.Principal.SecurityIdentifier]'S-1-1-0'
    $exeAcl = Get-Acl -LiteralPath $exePath
    $exeDenyUser = New-Object Security.AccessControl.FileSystemAccessRule($identity.User, 'Write,Delete', 'None', 'None', 'Deny')
    $exeDenyAll = New-Object Security.AccessControl.FileSystemAccessRule($everyoneSid, 'Write,Delete', 'None', 'None', 'Deny')
    $exeAcl.AddAccessRule($exeDenyUser)
    $exeAcl.AddAccessRule($exeDenyAll)
    Set-Acl -LiteralPath $exePath -AclObject $exeAcl

    $dirAcl = Get-Acl -LiteralPath $userDir
    $dirDenyDelChild = New-Object Security.AccessControl.FileSystemAccessRule($identity.User, 'DeleteSubdirectoriesAndFiles', 'None', 'None', 'Deny')
    $dirDenyDelChildAll = New-Object Security.AccessControl.FileSystemAccessRule($everyoneSid, 'DeleteSubdirectoriesAndFiles', 'None', 'None', 'Deny')
    $dirAcl.AddAccessRule($dirDenyDelChild)
    $dirAcl.AddAccessRule($dirDenyDelChildAll)
    Set-Acl -LiteralPath $userDir -AclObject $dirAcl

    try {
        $rbLog = Run-Msi '/i' 'NonAdmin_Rollback_DiskWrite_Failure' @(1603)
    } finally {
        try {
            $dirAcl.RemoveAccessRule($dirDenyDelChild) | Out-Null
            $dirAcl.RemoveAccessRule($dirDenyDelChildAll) | Out-Null
            Set-Acl -LiteralPath $userDir -AclObject $dirAcl
        } catch { Log-Child "warn: failed to restore dir ACL: $($_.Exception.Message)" }
        try {
            $exeAcl.RemoveAccessRule($exeDenyUser) | Out-Null
            $exeAcl.RemoveAccessRule($exeDenyAll) | Out-Null
            Set-Acl -LiteralPath $exePath -AclObject $exeAcl
        } catch { Log-Child "warn: failed to restore exe ACL: $($_.Exception.Message)" }
    }

    Dump-NonAdminState '1b-after-rollback'
    $sawExecInstall = Select-String -LiteralPath $rbLog -Pattern 'Executing op: ActionStart\(Name=InstallFiles' -Quiet
    $sawFileCopy = Select-String -LiteralPath $rbLog -Pattern 'Executing op: FileCopy\(' -Quiet
    $sawRollback = Select-String -LiteralPath $rbLog -Pattern 'Executing op: ActionStart\(Name=Rollback|Rolling back action:|Action: Rollback' -Quiet
    if (-not ($sawExecInstall -and $sawFileCopy)) { throw "Non-admin disk-write rollback log did not execute deferred InstallFiles FileCopy (sawExecInstall=$sawExecInstall sawFileCopy=$sawFileCopy)" }
    if (-not $sawRollback) { throw 'Non-admin disk-write rollback log did not record actual Rollback execution' }
    if ((Get-FileHash $exePath).Hash -ne $oldExeHash) { throw 'Non-admin disk-write rollback altered 0.8.4 ActaViva.exe' }
    if (-not (Test-Path -LiteralPath "$userDir\Uninstall.exe") -or (Get-FileHash "$userDir\Uninstall.exe").Hash -ne $oldUninstHash) {
        throw 'Non-admin disk-write rollback did not restore 0.8.4 Uninstall.exe'
    }
    if (Test-Path -LiteralPath "$userDir\.msi-managed") { throw 'Non-admin disk-write rollback left .msi-managed behind' }
    if (-not (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId")) { throw 'Non-admin disk-write rollback lost 0.8.4 Uninstall key' }
    if (@([MsiScopeHelper]::FindActaVivaProducts()).Count -ne 0) { throw 'Non-admin disk-write rollback left MSI product registered' }
    $arpAfterRb = @(Get-AllArpEntries)
    if ($arpAfterRb.Count -ne 1 -or $arpAfterRb[0].KeyName -ne $oldId) {
        throw "Non-admin disk-write rollback expected only $oldId ARP entry, found $($arpAfterRb.Count)"
    }
    $udAfterRb = @(Get-ChildUserDataEntries | Where-Object { $_.SID -in @($userSid, 'S-1-5-18') })
    if ($udAfterRb.Count -ne 0) { throw "Non-admin disk-write rollback left $($udAfterRb.Count) UserData records behind" }
    $linksAfterRb = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
    if ($linksAfterRb.Count -ne 1 -or $shell.CreateShortcut($linksAfterRb[0].FullName).TargetPath -ne $exePath) {
        throw "Non-admin disk-write rollback damaged Start Menu shortcut (count=$($linksAfterRb.Count))"
    }
    if (-not (Test-Path -LiteralPath $probe1b) -or [IO.File]::ReadAllText($probe1b) -ne 'nonadmin-1b-library-ok') {
        throw 'Non-admin disk-write rollback damaged library data'
    }
}
Reset-NonAdminState 'after-1b'

# 1c. Non-admin 0.8.4 EXE -> 0.9.1 MSI in-place takeover & uninstall
Run-SubItem '1c_Takeover_084_And_Uninstall' {
    $null = Run-WaitProc $exe084 '/S' 'NonAdmin_Install_084_For_Takeover' @(0) 120
    $exePath = "$userDir\ActaViva.exe"
    $oldExeHash = (Get-FileHash $exePath).Hash
    if (-not (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId")) { throw 'Non-admin 0.8.4 NSIS Uninstall key missing before takeover' }
    $libDir1c = Join-Path $env:APPDATA 'ActaViva'
    New-Item -ItemType Directory -Path $libDir1c -Force | Out-Null
    $probe1c = Join-Path $libDir1c 'probe-1c.txt'
    [IO.File]::WriteAllText($probe1c, 'nonadmin-1c-library-ok', $utf8NoBom)

    $null = Run-Msi '/i' 'NonAdmin_Takeover_084'
    if ((Get-FileHash $exePath).Hash -eq $oldExeHash) { throw 'Non-admin takeover did not overwrite 0.8.4 exe' }
    if (Test-Path -LiteralPath "$userDir\Uninstall.exe") { throw 'Non-admin takeover left Uninstall.exe behind' }
    if (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") { throw 'Non-admin takeover left dev.actaviva.app Uninstall key behind' }
    Assert-NonAdminInstalled '1c-takeover-084' $userSid
    if (-not (Test-Path -LiteralPath $probe1c) -or [IO.File]::ReadAllText($probe1c) -ne 'nonadmin-1c-library-ok') {
        throw 'Non-admin takeover damaged library data'
    }

    $null = Run-Msi '/x' 'NonAdmin_Takeover_Uninstall'
    Assert-NonAdminUninstalled '1c-takeover-uninstall' $userSid
    if (-not (Test-Path -LiteralPath $probe1c) -or [IO.File]::ReadAllText($probe1c) -ne 'nonadmin-1c-library-ok') {
        throw 'Non-admin uninstall damaged library data'
    }
}
Reset-NonAdminState 'after-1c'

$failedSubs = @($subResults | Where-Object { $_.Status -ne 'PASS' })
Log-Child '=== NON-ADMIN SUB-ITEM SUMMARY ==='
foreach ($sr in $subResults) {
    $l = "  [$($sr.Status)] $($sr.Name)"
    if ($sr.Error) { $l += " -- $($sr.Error)" }
    Log-Child $l
}
if ($failedSubs.Count -gt 0) {
    throw "Non-admin sub-items failed: $(($failedSubs | ForEach-Object { $_.Name }) -join ', ')"
}
Log-Child 'ALL NON-ADMIN CHECKS PASSED'
'@
        Set-Content -LiteralPath "$stageDir\run-nonadmin.ps1" -Value $childScript -Encoding utf8

        # Windows Server (GitHub's windows-2022 runner) defaults to DisableMSI=1
        # ("Non-assigned apps are disabled for non-admin users", returning 1625),
        # whereas Windows 10/11 desktop defaults to 0 (allowing non-admin per-user MSIs).
        # Temporarily set DisableMSI=0 to simulate desktop policy, and always restore
        # the exact original policy state in finally.
        $installerPolicyKey = 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\Installer'
        $policyKeyExisted = Test-Path -LiteralPath $installerPolicyKey
        $origDisableMsiExists = $false
        $origDisableMsiValue = $null
        if ($policyKeyExisted) {
            $polItem = Get-Item -LiteralPath $installerPolicyKey -ErrorAction SilentlyContinue
            if ($polItem -and ($polItem.GetValueNames() -contains 'DisableMSI')) {
                $origDisableMsiExists = $true
                $origDisableMsiValue = $polItem.GetValue('DisableMSI')
            }
        } else {
            New-Item -Path $installerPolicyKey -Force | Out-Null
        }
        New-ItemProperty -LiteralPath $installerPolicyKey -Name 'DisableMSI' -PropertyType DWord -Value 0 -Force | Out-Null
        Write-Step "Set DisableMSI=0 for non-admin desktop simulation (origKeyExisted=$policyKeyExisted origValueExists=$origDisableMsiExists origValue=$origDisableMsiValue)"

        $invokeNonAdminPhase = {
            param([string]$phaseName)
            $secPwd = ConvertTo-SecureString $stdPass -AsPlainText -Force
            $pwshExe = (Get-Command pwsh).Source
            $psi = [Diagnostics.ProcessStartInfo]::new($pwshExe, "-NoProfile -ExecutionPolicy Bypass -File `"$stageDir\run-nonadmin.ps1`" -Phase $phaseName")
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
                if (-not $proc.WaitForExit(240000)) {
                    Dump-RelevantProcesses "non-admin $phaseName timeout (240s)"
                    $proc.Kill($true)
                    throw "Non-admin helper ($phaseName) timed out after 240s"
                }
                $null = [Threading.Tasks.Task]::WaitAll(@($outTask, $errTask), 10000)
                $stdOut = if ($outTask.IsCompletedSuccessfully) { $outTask.Result } else { Read-TextShared "$stageDir\logs\nonadmin-child.log" }
                $stdErr = if ($errTask.IsCompletedSuccessfully) { $errTask.Result } else { '' }
                [IO.File]::AppendAllText("$logs\nonadmin.log", "=== PHASE $phaseName ===`r`n$stdOut`r`n--- STDERR ---`r`n$stdErr`r`n", $utf8NoBom)
                foreach ($line in ($stdOut -split "`r?`n")) { if ($line) { Write-Step "  $line" } }
                if ($stdErr.Trim()) { Write-Step "  [nonadmin $phaseName stderr] $($stdErr.Trim())" }
                return $proc.ExitCode
            } finally { $proc.Dispose() }
        }

        $nonAdminFailures = [Collections.Generic.List[string]]::new()
        try {
            $rc1 = & $invokeNonAdminPhase 'Install1a'
            if ($rc1 -ne 0) {
                $nonAdminFailures.Add("Install1a exited $rc1")
            } else {
                # Admin-side cross-account isolation check while actaviva_std has ActaViva installed:
                # administrator's Start Menu, CommonPrograms, %LOCALAPPDATA%\Programs, and Program Files
                # must NOT contain ActaViva, and UserData must belong only to actaviva_std's SID.
                try {
                    $adminMenuLinks = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
                    $commonMenuLinks = @(Get-ChildItem -LiteralPath $commonPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
                    Assert-True ($adminMenuLinks.Count -eq 0) "Admin Start Menu unexpectedly has ActaViva shortcut during non-admin install (count=$($adminMenuLinks.Count))"
                    Assert-True ($commonMenuLinks.Count -eq 0) "Common Start Menu unexpectedly has ActaViva shortcut during non-admin install (count=$($commonMenuLinks.Count))"
                    Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultUserDir 'ActaViva.exe'))) "Admin LOCALAPPDATA\\Programs unexpectedly has ActaViva.exe during non-admin install"
                    Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultMachineDir 'ActaViva.exe'))) "Program Files unexpectedly has ActaViva.exe during non-admin install"
                    $adminViewUd = @(Get-UserDataRecords)
                    $stdUd = @($adminViewUd | Where-Object { $_.SID -eq $stdSid })
                    $adminUd = @($adminViewUd | Where-Object { $_.SID -eq $currentSid })
                    $sysUd = @($adminViewUd | Where-Object { $_.SID -eq 'S-1-5-18' })
                    Assert-True ($stdUd.Count -eq 1) "Admin view expected 1 UserData record under actaviva_std SID $stdSid, found $($stdUd.Count)"
                    Assert-True ($adminUd.Count -eq 0) "Admin view unexpectedly found UserData under admin SID $currentSid"
                    Assert-True ($sysUd.Count -eq 0) "Admin view unexpectedly found per-machine S-1-5-18 UserData during non-admin install"
                    Write-Step "PASS: Admin cross-account isolation verified (admin Start Menu=0, CommonPrograms=0, admin LOCALAPPDATA=absent, UserData only under $stdSid)"
                } catch {
                    $nonAdminFailures.Add("AdminIsolationCheck: $($_.Exception.Message)")
                }
            }

            $rc2 = & $invokeNonAdminPhase 'RemainingChecks'
            if ($rc2 -ne 0) {
                $nonAdminFailures.Add("RemainingChecks exited $rc2")
            }

            Assert-True ($nonAdminFailures.Count -eq 0) ("Non-admin group failed: " + ($nonAdminFailures -join '; '))
        } finally {
            if ($origDisableMsiExists) {
                New-ItemProperty -LiteralPath $installerPolicyKey -Name 'DisableMSI' -PropertyType DWord -Value $origDisableMsiValue -Force | Out-Null
            } else {
                Remove-ItemProperty -LiteralPath $installerPolicyKey -Name 'DisableMSI' -ErrorAction SilentlyContinue
                if (-not $policyKeyExisted) {
                    $remProps = Get-Item -LiteralPath $installerPolicyKey -ErrorAction SilentlyContinue
                    if ($remProps -and $remProps.ValueCount -eq 0 -and $remProps.SubKeyCount -eq 0) {
                        Remove-Item -LiteralPath $installerPolicyKey -Force -ErrorAction SilentlyContinue
                    }
                }
            }
            Write-Step "Restored DisableMSI policy (origValueExists=$origDisableMsiExists origValue=$origDisableMsiValue)"
            Get-ChildItem -LiteralPath "$stageDir\logs" -File -ErrorAction SilentlyContinue |
                Copy-Item -Destination $logs -Force -ErrorAction SilentlyContinue
            Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue
            & net user $stdUser /delete 2>$null | Out-Null
            $prof = Get-CimInstance -ClassName Win32_UserProfile -ErrorAction SilentlyContinue | Where-Object { $_.LocalPath -like "*\$stdUser" }
            if ($prof) { $prof | Remove-CimInstance -ErrorAction SilentlyContinue }
        }
    }

    # 2. PORTABLE ZIP END-TO-END
    Invoke-TestGroup '2_Portable_ZIP_E2E' {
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

        # Wait for WebView2 child processes (msedgewebview2.exe flushing data\webview2)
        # to exit before moving the portable folder; fails immediately if ActaViva.exe itself lingers.
        Wait-DirProcessesReleased $appA 20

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
        Wait-DirProcessesReleased $portB 20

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
            try {
                $roErrTask = $roProc.StandardError.ReadToEndAsync()
                if (-not $roProc.WaitForExit(30000)) {
                    Dump-RelevantProcesses 'read-only portable CLI timeout (30s)'
                    $roProc.Kill($true)
                    throw 'Read-only portable CLI timed out after 30s'
                }
                $null = $roErrTask.Wait(5000)
                $roErr = if ($roErrTask.IsCompletedSuccessfully) { $roErrTask.Result } else { '' }
                Write-Step "Read-only portable exit=$($roProc.ExitCode) stderr=$($roErr.Trim())"
                Assert-True ($roProc.ExitCode -ne 0) 'Read-only portable must exit non-zero'
                Assert-True (-not (Test-Path -LiteralPath (Join-Path $cleanAppData 'ActaViva'))) 'Read-only portable silently fell back to APPDATA'
            } finally { $roProc.Dispose() }
        } finally {
            $acl.RemoveAccessRule($denyRule) | Out-Null
            Set-Acl -LiteralPath $roDir -AclObject $acl
        }
    }

    # 3. FRESH PER-USER MSI (ELEVATED RUNNERADMIN)
    Invoke-TestGroup '3_Fresh_PerUser_MSI' {
        Invoke-Msi '/i' $CandidateMSI '' 'Fresh_PerUser_Install'
        $null = Assert-UninstallState -Scope ElevatedPerUser -Context 'after Fresh_PerUser_Install'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultUserDir 'ActaViva.exe')) 'Per-user MSI exe missing'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultUserDir '.msi-managed')) 'Per-user MSI marker missing'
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
        $null = Assert-UninstallState -Scope None -Context 'after Fresh_PerUser_Uninstall'
        Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultUserDir 'ActaViva.exe'))) 'Per-user MSI exe remained after uninstall'
        Assert-True (@(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -eq 0) 'Per-user Start Menu shortcut remained after uninstall'
        Assert-True (Test-Path -LiteralPath "$freshHome\settings.json") 'Uninstall deleted library'
        Assert-OtherStartupUntouched 'after fresh per-user uninstall'
    }

    # 4. FRESH PER-MACHINE MSI
    Invoke-TestGroup '4_Fresh_PerMachine_MSI' {
        Invoke-Msi '/i' $CandidateMSI 'ALLUSERS=1' 'Fresh_PerMachine_Install'
        $null = Assert-UninstallState -Scope PerMachine -Context 'after Fresh_PerMachine_Install'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultMachineDir 'ActaViva.exe')) 'Per-machine MSI exe missing'
        Assert-True (Test-Path -LiteralPath (Join-Path $defaultMachineDir '.msi-managed')) 'Per-machine MSI marker missing'
        $commonLinks = @(Get-ChildItem -LiteralPath $commonPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
        $userLinksDuringMachine = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
        Assert-True ($commonLinks.Count -eq 1) "Expected 1 per-machine Start Menu shortcut, found $($commonLinks.Count)"
        Assert-True ($userLinksDuringMachine.Count -eq 0) "Unexpected per-user Start Menu shortcut during per-machine install ($($userLinksDuringMachine.Count))"
        Assert-True ($shell.CreateShortcut($commonLinks[0].FullName).TargetPath -eq (Join-Path $defaultMachineDir 'ActaViva.exe')) "Per-machine Start Menu shortcut target mismatch: $($shell.CreateShortcut($commonLinks[0].FullName).TargetPath)"
        Assert-True ((Read-Reg 'HKLM:\Software\Classes\actaviva\shell\open\command' '') -eq "`"$defaultMachineDir\ActaViva.exe`" `"%1`"") 'Per-machine actaviva URL handler missing'
        Assert-True ((Read-Reg 'HKLM:\Software\Classes\jide\shell\open\command' '') -eq "`"$defaultMachineDir\ActaViva.exe`" `"%1`"") 'Per-machine jide URL handler missing'
        Invoke-Msi '/x' $CandidateMSI 'ALLUSERS=1' 'Fresh_PerMachine_Uninstall'
        $null = Assert-UninstallState -Scope None -Context 'after Fresh_PerMachine_Uninstall'
        Assert-True (-not (Test-Path -LiteralPath (Join-Path $defaultMachineDir 'ActaViva.exe'))) 'Per-machine MSI exe remained after uninstall'
        Assert-True (@(Get-ChildItem -LiteralPath $commonPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -eq 0) 'Per-machine Start Menu shortcut remained after uninstall'
        Assert-True (-not (Test-Path -LiteralPath 'HKLM:\Software\Classes\actaviva')) 'Per-machine actaviva URL handler remained after uninstall'
        Assert-True (-not (Test-Path -LiteralPath 'HKLM:\Software\Classes\jide')) 'Per-machine jide URL handler remained after uninstall'
        Assert-OtherStartupUntouched 'after fresh per-machine uninstall'
    }

    # 5. IN-PLACE TAKEOVER FROM 0.8.4 (DEFAULT & CUSTOM DIR, LOGIN ENABLED/DISABLED/ABSENT)
    Invoke-TestGroup '5_Takeover_084_Default_And_Custom' {
        $takeoverCases = @(
            @{ Loc = 'default'; Mode = 'enabled'  },
            @{ Loc = 'custom';  Mode = 'disabled' },
            @{ Loc = 'default'; Mode = 'absent'   }
        )
        foreach ($tc in $takeoverCases) {
            $loc = $tc.Loc
            $loginMode = $tc.Mode
            $tag = "$loc-$loginMode"
            $fx = Join-Path $root "takeover-084-$tag"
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
            Invoke-Proc $Previous084Exe $opt "Install_084_$tag"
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
            Assert-True (-not (Test-Path -LiteralPath "$cfgDir\$newId")) "New window-state dir unexpectedly existed before takeover ($tag)"

            $stateFile = "$cfgDir\$oldId\window-state.json"
            $st = Get-Content $stateFile -Raw | ConvertFrom-Json -AsHashtable
            Assert-True ($st.main.width -gt 0 -and $st.main.height -gt 0) "Missing original window dimensions ($tag)"
            $st['upgradeProbe'] = $st.main
            $st | ConvertTo-Json -Depth 5 | Set-Content $stateFile -Encoding utf8NoBOM

            $flag = $null
            if ($loginMode -ne 'absent') {
                $flag = [byte[]]::new(12); $flag[0] = if ($loginMode -eq 'enabled') { 2 } else { 3 }
                New-ItemProperty "$hkcuBase\Run" -Name $oldId -PropertyType String -Value $loginCmd -Force | Out-Null
                New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $oldId -PropertyType Binary -Value $flag -Force | Out-Null
            } else {
                Remove-ItemProperty "$hkcuBase\Run" -Name $oldId -ErrorAction SilentlyContinue
                Remove-ItemProperty "$hkcuBase\Run" -Name $newId -ErrorAction SilentlyContinue
                Remove-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $oldId -ErrorAction SilentlyContinue
                Remove-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $newId -ErrorAction SilentlyContinue
            }

            # Per-machine MSI must refuse while current user has legacy per-user EXE.
            if ($loginMode -ne 'absent') {
                Invoke-Msi '/i' $CandidateMSI 'ALLUSERS=1' "Block_PerMachine_Over_084_$tag" @(1603)
                Assert-True ((Get-FileHash $exe).Hash -eq $oldExeHash) 'Blocked per-machine MSI modified old EXE'
            }

            # Per-user MSI takes over in place.
            Invoke-Msi '/i' $CandidateMSI '' "Takeover_084_$tag"
            $null = Assert-UninstallState -Scope ElevatedPerUser -Context "after Takeover_084_$tag"
            Assert-True ((Get-FileHash $exe).Hash -ne $oldExeHash) "ActaViva.exe not overwritten ($tag)"
            Assert-True ((Get-FileHash "$dir\Sqlitecore.dll").Hash -ne $oldSqliteHash -or (Test-Path "$dir\tinyasr.dll")) "DLLs not updated ($tag)"
            Assert-True (Test-Path -LiteralPath "$dir\.msi-managed") "MSI marker missing ($tag)"
            Assert-True (-not (Test-Path -LiteralPath "$dir\Uninstall.exe")) "Legacy Uninstall.exe remained ($tag)"
            Assert-True (-not (Test-Path -LiteralPath "$dir\.mygo-files")) "Legacy .mygo-files remained ($tag)"
            if ($loc -eq 'custom') {
                Assert-True ((Test-Path -LiteralPath $userKeepFile) -and (Get-FileHash $userKeepFile).Hash -eq $userKeepHash) 'Custom dir user file deleted during takeover'
                Assert-True ((Test-Path -LiteralPath $userKeepSub) -and (Get-FileHash $userKeepSub).Hash -eq $userKeepSubHash) 'Custom dir user subfolder file deleted during takeover'
                Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\ActaViva.exe")) 'Custom-dir takeover also created default dir copy'
            }
            $smLinks = @(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File)
            Assert-True ($smLinks.Count -eq 1 -and $smLinks[0].Name -eq 'ActaViva.lnk' -and $shell.CreateShortcut($smLinks[0].FullName).TargetPath -eq $exe) "Start Menu shortcut mismatch ($tag)"
            foreach ($scheme in 'actaviva', 'jide') {
                Assert-True ((Read-Reg "HKCU:\Software\Classes\$scheme\shell\open\command" '') -eq "`"$exe`" `"%1`"") "URL handler $scheme mismatch after takeover ($tag)"
            }
            foreach ($ext in $extensions) {
                Assert-True (Test-Path -LiteralPath "HKCU:\Software\Classes\$newId.$ext") "Missing new ProgID $newId.$ext ($tag)"
                Assert-True (-not (Test-Path -LiteralPath "HKCU:\Software\Classes\$oldId.$ext")) "Legacy ProgID $oldId.$ext remained ($tag)"
                Assert-True ($null -ne (Read-Reg "HKCU:\Software\Classes\.$ext\OpenWithProgids" "$newId.$ext")) "Missing new OpenWith $ext ($tag)"
                Assert-True ($null -eq (Read-Reg "HKCU:\Software\Classes\.$ext\OpenWithProgids" "$oldId.$ext")) "Duplicate old OpenWith $ext ($tag)"
            }

            Open-And-Close-GUI $exe $homeDir $vpDir $cfgDir $true "$cfgDir\$newId\window-state.json"
            Assert-True (-not (Test-Path -LiteralPath $stateFile)) "Old window-state.json not migrated ($tag)"
            $after = Get-Content "$cfgDir\$newId\window-state.json" -Raw | ConvertFrom-Json
            Assert-True ($after.upgradeProbe.width -eq $st.main.width -and $after.upgradeProbe.height -eq $st.main.height) "Migrated window state width/height lost ($tag)"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $oldId)) "Old login Run value remained ($tag)"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $oldId)) "Old login StartupApproved value remained ($tag)"
            if ($loginMode -eq 'absent') {
                Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $newId)) "Login Run was enabled unexpectedly ($tag)"
                Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId)) "Login StartupApproved was created unexpectedly ($tag)"
            } else {
                Assert-True ((Read-Reg "$hkcuBase\Run" $newId) -eq $loginCmd) "Login command not migrated ($tag)"
                Assert-True (((Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId) -join ',') -eq ($flag -join ',')) "Login approval state changed ($tag)"
            }
            Assert-True ((Get-FileHash $probe).Hash -eq $probeHash) "Library probe changed ($tag)"

            Invoke-Msi '/x' $CandidateMSI '' "Uninstall_After_084_$tag"
            $null = Assert-UninstallState -Scope None -Context "after Uninstall_After_084_$tag"
            Assert-True (-not (Test-Path -LiteralPath $exe)) "Exe remained after MSI uninstall ($tag)"
            Assert-True (-not (Test-Path -LiteralPath "$desktop\ActaViva.lnk")) "Desktop shortcut remained after MSI uninstall ($tag)"
            Assert-True (@(Get-ChildItem -LiteralPath $userPrograms -Filter '*ActaViva*.lnk' -Recurse -File).Count -eq 0) "Start Menu shortcut remained after MSI uninstall ($tag)"
            if ($loc -eq 'custom') {
                Assert-True ((Test-Path -LiteralPath $userKeepFile) -and (Get-FileHash $userKeepFile).Hash -eq $userKeepHash) 'Custom dir user file deleted during MSI uninstall'
                Assert-True ((Test-Path -LiteralPath $userKeepSub) -and (Get-FileHash $userKeepSub).Hash -eq $userKeepSubHash) 'Custom dir user subfolder file deleted during MSI uninstall'
                foreach ($appFile in 'ActaViva.exe', 'Sqlitecore.dll', 'tinyasr.dll', '.msi-managed') {
                    Assert-True (-not (Test-Path -LiteralPath (Join-Path $dir $appFile))) "App file $appFile remained in custom dir after uninstall"
                }
            } else {
                Assert-True (-not (Test-Path -LiteralPath $dir)) "Default install dir remained after MSI uninstall ($tag)"
            }
            foreach ($scheme in 'actaviva', 'jide') {
                Assert-True (-not (Test-Path -LiteralPath "HKCU:\Software\Classes\$scheme")) "URL handler $scheme remained after MSI uninstall ($tag)"
            }
            foreach ($id in $oldId, $newId) {
                foreach ($ext in $extensions) {
                    Assert-True (-not (Test-Path -LiteralPath "HKCU:\Software\Classes\$id.$ext")) "ProgID $id.$ext remained after MSI uninstall ($tag)"
                    Assert-True ($null -eq (Read-Reg "HKCU:\Software\Classes\.$ext\OpenWithProgids" "$id.$ext")) "OpenWith $id.$ext remained after MSI uninstall ($tag)"
                }
            }
            Assert-True ((Get-FileHash $probe).Hash -eq $probeHash) "Library changed on uninstall ($tag)"
            Assert-True (Test-Path -LiteralPath "$cfgDir\$newId\window-state.json") "Window state deleted on uninstall ($tag)"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $newId)) "Login Run value remained after MSI uninstall ($tag)"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId)) "Login StartupApproved value remained after MSI uninstall ($tag)"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $oldId)) "Legacy login Run value remained after MSI uninstall ($tag)"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $oldId)) "Legacy login StartupApproved value remained after MSI uninstall ($tag)"
            Assert-OtherStartupUntouched "after 0.8.4 takeover uninstall ($tag)"
        }
    }

    # 6. IN-PLACE TAKEOVER FROM v0.9.1-rc.1 (SAME VERSION EXE + UNVERSIONED DLL)
    Invoke-TestGroup '6_Takeover_091_RC1' {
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
        $null = Assert-UninstallState -Scope ElevatedPerUser -Context 'after Takeover_091_rc1'
        Assert-True ((Get-FileHash $rcExe).Hash -ne $rcExeHash) 'Same-version ActaViva.exe was NOT replaced'
        Assert-True ((Get-FileHash "$defaultUserDir\Sqlitecore.dll").Hash -ne $staleDllHash) 'Unversioned Sqlitecore.dll was NOT replaced'
        Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe")) 'rc.1 Uninstall.exe remained'
        Open-And-Close-GUI $rcExe $rcHome $rcVP $rcCfg $true "$rcCfg\$newId\window-state.json"
        Invoke-Msi '/x' $CandidateMSI '' 'Uninstall_After_rc1'
        $null = Assert-UninstallState -Scope None -Context 'after Uninstall_After_rc1'
    }

    # 7. SAME-VERSION (0.9.1), DIFFERENT-PRODUCTCODE MSI UPGRADE + LOGIN CLEANUP
    Invoke-TestGroup '7_SameVersion_DifferentProductCode_Upgrade' {
        $secondMsi = Join-Path $root 'ActaViva-same-version-2.msi'
        $secondProductCode = New-ClonedProductCodeMSI $CandidateMSI $secondMsi
        Write-Step "Cloned same-version MSI with new ProductCode=$secondProductCode"

        $sameCases = @(
            @{ Name = 'PerUser_Default'; InstallExtra = ''; UpgradeExtra = ''; Scope = 'ElevatedPerUser'; ExpectedDir = $defaultUserDir; LoginEnabled = $true },
            @{ Name = 'PerUser_Custom';  InstallExtra = "INSTALLFOLDER=`"$root\Custom MSI Dir`""; UpgradeExtra = ''; Scope = 'ElevatedPerUser'; ExpectedDir = "$root\Custom MSI Dir"; LoginEnabled = $false },
            @{ Name = 'PerMachine';      InstallExtra = 'ALLUSERS=1'; UpgradeExtra = 'ALLUSERS=1'; Scope = 'PerMachine'; ExpectedDir = $defaultMachineDir; LoginEnabled = $true }
        )
        foreach ($scCase in $sameCases) {
            $svHome = Join-Path $root ("sv-home-" + $scCase.Name)
            New-Item -ItemType Directory -Path $svHome -Force | Out-Null
            $svProbe = Join-Path $svHome 'library.probe'
            [IO.File]::WriteAllText($svProbe, 'same-version-probe-' + $scCase.Name)
            [IO.File]::WriteAllText((Join-Path $svHome 'settings.json'), '{"guide":"done","agent_net":"off","languages":true}')

            Invoke-Msi '/i' $CandidateMSI $scCase.InstallExtra ("SameVer_First_" + $scCase.Name)
            $firstCode = Assert-UninstallState -Scope $scCase.Scope -Context ("after SameVer_First_" + $scCase.Name)
            Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe')) "First same-version MSI missing in $($scCase.ExpectedDir)"

            # Seed app-managed Open-at-Login state (enabled or disabled) before same-version upgrade.
            $svLoginCmd = "`"$(Join-Path $scCase.ExpectedDir 'ActaViva.exe')`" --mygo-opened-at-login"
            $svFlag = [byte[]]::new(12); $svFlag[0] = if ($scCase.LoginEnabled) { 2 } else { 3 }
            New-ItemProperty "$hkcuBase\Run" -Name $newId -PropertyType String -Value $svLoginCmd -Force | Out-Null
            New-ItemProperty "$hkcuBase\Explorer\StartupApproved\Run" -Name $newId -PropertyType Binary -Value $svFlag -Force | Out-Null

            # Upgrade with same version (0.9.1) and different ProductCode (no INSTALLFOLDER passed for custom dir).
            Invoke-Msi '/i' $secondMsi $scCase.UpgradeExtra ("SameVer_Second_" + $scCase.Name)
            $afterCode = Assert-UninstallState -Scope $scCase.Scope -ExpectedProductCode $secondProductCode -Context ("after SameVer_Second_" + $scCase.Name)
            Assert-True ($afterCode -ne $firstCode) "ProductCode did not change after same-version upgrade ($($scCase.Name))"
            Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe')) "Expected install dir preserved ($($scCase.ExpectedDir))"
            Assert-True (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir '.msi-managed')) "Expected .msi-managed in $($scCase.ExpectedDir)"
            Assert-True ((Get-Content -LiteralPath $svProbe -Raw) -eq ('same-version-probe-' + $scCase.Name)) "Library probe changed ($($scCase.Name))"
            Assert-True (Test-Path -LiteralPath (Join-Path $svHome 'settings.json')) "Settings missing ($($scCase.Name))"
            Assert-True ((Read-Reg "$hkcuBase\Run" $newId) -eq $svLoginCmd) "Same-version upgrade altered login Run entry ($($scCase.Name))"
            Assert-True (((Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId) -join ',') -eq ($svFlag -join ',')) "Same-version upgrade altered login StartupApproved state ($($scCase.Name))"
            Assert-OtherStartupUntouched "after same-version upgrade ($($scCase.Name))"

            # True uninstall must remove ActaViva's login entries while keeping other apps untouched.
            Invoke-Msi '/x' $secondMsi $scCase.UpgradeExtra ("SameVer_Uninstall_" + $scCase.Name)
            $null = Assert-UninstallState -Scope None -Context ("after SameVer_Uninstall_" + $scCase.Name)
            Assert-True (-not (Test-Path -LiteralPath (Join-Path $scCase.ExpectedDir 'ActaViva.exe'))) "Exe remained after same-version cleanup ($($scCase.Name))"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Run" $newId)) "Login Run value remained after MSI uninstall ($($scCase.Name))"
            Assert-True ($null -eq (Read-Reg "$hkcuBase\Explorer\StartupApproved\Run" $newId)) "Login StartupApproved value remained after MSI uninstall ($($scCase.Name))"
            Assert-OtherStartupUntouched "after same-version uninstall ($($scCase.Name))"
        }
    }

    # 8. ROLLBACK SAFETY: POST-COPY DEFERRED FAILURE & USER CANCEL
    #    (Disk-write failure rollback is covered in Group 1b under the non-admin user
    #     where NTFS Deny ACLs are enforced without SeRestorePrivilege.)
    Invoke-TestGroup '8_Rollback_Safety' {
        $rbFx = Join-Path $root 'rollback-084'
        $rbHome = "$rbFx\library"; $rbVP = "$rbFx\voices"; $rbCfg = "$rbFx\config"
        New-Item -ItemType Directory -Path $rbHome, $rbVP, $rbCfg -Force | Out-Null
        [IO.File]::WriteAllText("$rbHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Invoke-Proc $Previous084Exe '/S' 'Install_084_For_Rollback'
        $rbExe = "$defaultUserDir\ActaViva.exe"
        $rbOrigExeHash = (Get-FileHash $rbExe).Hash
        $rbOrigUninstHash = (Get-FileHash "$defaultUserDir\Uninstall.exe").Hash

        # 8a. Deterministic failure AFTER InstallFiles & LegacyNSISCleanup using a test-only
        # cloned MSI with deferred WixFailWhenDeferred right before InstallFinalize.
        $failMsi = Join-Path $root 'ActaViva-force-rollback.msi'
        New-FailingRollbackMSI $CandidateMSI $failMsi
        Invoke-Msi '/i' $failMsi '' 'Rollback_PostCopy_Deferred_Failure' @(1603)
        Assert-MsiLogHasRollback $script:LastMsiLog '8a post-copy deferred failure' $true
        Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'Post-copy rollback did not restore 0.8.4 ActaViva.exe'
        Assert-True ((Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") -and ((Get-FileHash "$defaultUserDir\Uninstall.exe").Hash -eq $rbOrigUninstHash)) 'Post-copy rollback did not restore Uninstall.exe'
        Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\.msi-managed")) 'Post-copy rollback left .msi-managed behind'
        Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'Post-copy rollback did not restore 0.8.4 Uninstall key'
        Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
        Write-Step 'PASS: 8a Post-copy deferred failure rollback'

        # 8b. User cancel during deferred InstallFiles AFTER at least one new file
        # (.msi-managed) has been copied on disk, so Windows Installer executes a
        # real rollback (not a script-generation-only abort).
        $cancelLog = Join-Path $logs 'Rollback_UserCancel_InstallFiles.msi.log'
        $script:LastMsiLog = $cancelLog
        $cancelScriptPath = Join-Path $root 'run-cancel-test.ps1'
        $cancelScript = @'
param([string]$MsiPath, [string]$LogPath, [string]$MarkerPath)
Add-Type -TypeDefinition @"
using System;
using System.IO;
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
    public static uint InstallAndCancelOnCopy(string msiPath, string cmdLine, string logPath, string markerPath) {
        IntPtr hwnd = IntPtr.Zero;
        MsiSetInternalUI(2, ref hwnd); // INSTALLUILEVEL_NONE
        if (!string.IsNullOrEmpty(logPath)) {
            MsiEnableLog(0x00001FFF, logPath, 0);
        }
        bool inInstallFiles = false;
        int actionDataSeen = 0;
        bool cancelled = false;
        InstallUIHandler handler = (ctx, msgType, msg) => {
            uint type = msgType & 0xFF000000;
            if (type == 0x08000000 && msg != null) { // INSTALLMESSAGE_ACTIONSTART
                inInstallFiles = msg.IndexOf("InstallFiles", StringComparison.OrdinalIgnoreCase) >= 0;
            }
            if (inInstallFiles && type == 0x09000000 && !string.IsNullOrEmpty(msg)) { // INSTALLMESSAGE_ACTIONDATA
                actionDataSeen++;
            }
            // Wait until the deferred execution phase has physically written at least
            // the first payload file (.msi-managed) to disk (never cancel during
            // immediate script generation before files are touched).
            bool markerWritten = !string.IsNullOrEmpty(markerPath) && File.Exists(markerPath);
            if (!cancelled && markerWritten && (type == 0x09000000 || type == 0x0A000000)) {
                cancelled = true;
                Console.WriteLine("[cancel-helper] cancelling after marker written on disk (actionDataSeen=" + actionDataSeen + ", msgType=0x" + type.ToString("X8") + ")");
                return 2; // IDCANCEL
            }
            return 1; // IDOK
        };
        var prev = MsiSetExternalUI(handler, 0x00000100 | 0x00000200 | 0x00000400, IntPtr.Zero);
        try {
            uint rc = MsiInstallProduct(msiPath, cmdLine);
            Console.WriteLine("[cancel-helper] MsiInstallProduct rc=" + rc + " cancelled=" + cancelled + " actionDataSeen=" + actionDataSeen);
            return rc;
        } finally {
            MsiSetExternalUI(prev, 0, IntPtr.Zero);
            MsiEnableLog(0, null, 0);
            GC.KeepAlive(handler);
        }
    }
}
"@
$rc = [MsiCancelHelper]::InstallAndCancelOnCopy($MsiPath, 'REBOOT=ReallySuppress', $LogPath, $MarkerPath)
exit ([int]$rc)
'@
        Set-Content -LiteralPath $cancelScriptPath -Value $cancelScript -Encoding utf8
        $pwshExe = (Get-Command pwsh).Source
        $cancelCode = Invoke-Proc $pwshExe "-NoProfile -ExecutionPolicy Bypass -File `"$cancelScriptPath`" -MsiPath `"$CandidateMSI`" -LogPath `"$cancelLog`" -MarkerPath `"$defaultUserDir\.msi-managed`"" 'Rollback_UserCancel_InstallFiles' @(1602) 120
        Write-Step "User cancel test exit=$cancelCode"
        Assert-MsiLogHasRollback $cancelLog '8b user cancel' $true
        Assert-True ((Get-FileHash $rbExe).Hash -eq $rbOrigExeHash) 'User-cancel rollback did not restore 0.8.4 ActaViva.exe'
        Assert-True (Test-Path -LiteralPath "$defaultUserDir\Uninstall.exe") 'User-cancel rollback did not restore Uninstall.exe'
        Assert-True (-not (Test-Path -LiteralPath "$defaultUserDir\.msi-managed")) 'User-cancel rollback left .msi-managed behind'
        Assert-True (Test-Path -LiteralPath "$hkcuBase\Uninstall\$oldId") 'User-cancel rollback did not restore 0.8.4 Uninstall key'
        Open-And-Close-GUI $rbExe $rbHome $rbVP $rbCfg $false "$rbCfg\$oldId\window-state.json"
        Write-Step 'PASS: 8b User cancel rollback'
    }

    # 9. RUNNING APP DURING SILENT MSI INSTALL & LEGACY EXE OVER MSI OBSERVATION
    Invoke-TestGroup '9_Running_App_And_Legacy_EXE_Over_MSI' {
        # 9a. Running NEW 0.9.1 MSI app closed by silent same-version MSI upgrade:
        # must exit cleanly (code 0, no panic, 0 remaining ActaViva processes) and MSI must return 0.
        # Uses file-based stdout/stderr redirection so WebView2 children cannot deadlock pipe EOF.
        $newFx = Join-Path $root 'running-new-091'
        $newHome = "$newFx\library"; $newVP = "$newFx\voices"; $newCfg = "$newFx\config"
        New-Item -ItemType Directory -Path $newHome, $newVP, $newCfg -Force | Out-Null
        [IO.File]::WriteAllText("$newHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Invoke-Msi '/i' $CandidateMSI '' 'Install_091_For_Running_Test'
        $upgradeMsi = Join-Path $root 'ActaViva-running-upgrade.msi'
        $null = New-ClonedProductCodeMSI $CandidateMSI $upgradeMsi

        $newExe = "$defaultUserDir\ActaViva.exe"
        $newOutFile = Join-Path $logs 'running-091.stdout.log'
        $newErrFile = Join-Path $logs 'running-091.stderr.log'
        $runningNew = Start-GuiWithFileLogs $newExe $newHome $newVP $newCfg $newOutFile $newErrFile
        try {
            $limit = [DateTime]::UtcNow.AddSeconds(45)
            do { Start-Sleep -Milliseconds 200; $runningNew.Refresh() } until (($runningNew.MainWindowHandle -ne [IntPtr]::Zero -and (Test-Path -LiteralPath "$newHome\.pipeline.lock")) -or [DateTime]::UtcNow -gt $limit)
            if ($runningNew.MainWindowHandle -eq [IntPtr]::Zero) {
                Dump-RelevantProcesses '9a 0.9.1 startup timeout'
                throw 'Could not open 0.9.1 within 45s for running-app test'
            }
            $upExit = Invoke-Msi '/i' $upgradeMsi '' 'Silent_Upgrade_While_091_Running' @(0) 120
            $exitedInTime = $runningNew.WaitForExit(15000)
            if (-not $exitedInTime) { Dump-RelevantProcesses '9a 0.9.1 still running after msiexec exit=0' }
            $appExitCode = if ($exitedInTime) { $runningNew.ExitCode } else { -1 }
            $newOut = Read-TextShared $newOutFile
            $newErr = Read-TextShared $newErrFile
            $leftover = @(Get-Process -Name 'ActaViva' -ErrorAction SilentlyContinue)
            Write-Step "9a 0.9.1 running-app upgrade: msiExit=$upExit appExited=$exitedInTime appExitCode=$appExitCode remainingActaViva=$($leftover.Count)"
            if ($leftover.Count -gt 0) { Dump-RelevantProcesses '9a leftover ActaViva processes' }
            Assert-True $exitedInTime 'Running 0.9.1 app did not exit during silent MSI upgrade'
            Assert-True ($leftover.Count -eq 0) "Expected 0 remaining ActaViva processes after silent upgrade, found $($leftover.Count)"
            Assert-True ($appExitCode -eq 0) "Running 0.9.1 app exited non-zero ($appExitCode): $newErr"
            Assert-True (($newOut + "`n" + $newErr) -notmatch 'panic:') "Running 0.9.1 app panicked on shutdown: $newErr"
        } finally {
            if (-not $runningNew.HasExited) { try { $runningNew.Kill($true) } catch {} }
            $runningNew.Dispose()
        }
        Reset-ActaVivaInstallState 'between-9a-9b'

        # 9b. Running legacy 0.8.4 EXE closed by silent 0.9.1 MSI takeover:
        # 0.8.4 has two known unfixable shutdown defects (watchTouched nil-DB panic and
        # MyGo's WM_ENDSESSION loop hang if it avoids the panic). If 0.8.4 exits, MSI must
        # return 0 with 0 lingering processes; if 0.8.4 fails to exit, MSI must return 3010
        # (reboot required) rather than silently returning 0 with an old process running.
        $runFx = Join-Path $root 'running-legacy-084'
        $runHome = "$runFx\library"; $runVP = "$runFx\voices"; $runCfg = "$runFx\config"
        New-Item -ItemType Directory -Path $runHome, $runVP, $runCfg -Force | Out-Null
        [IO.File]::WriteAllText("$runHome\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        Invoke-Proc $Previous084Exe '/S' 'Install_084_For_Running_Test'
        $runExe = "$defaultUserDir\ActaViva.exe"
        $oldOutFile = Join-Path $logs 'running-084.stdout.log'
        $oldErrFile = Join-Path $logs 'running-084.stderr.log'
        $running = Start-GuiWithFileLogs $runExe $runHome $runVP $runCfg $oldOutFile $oldErrFile
        try {
            $limit = [DateTime]::UtcNow.AddSeconds(45)
            do { Start-Sleep -Milliseconds 200; $running.Refresh() } until ($running.MainWindowHandle -ne [IntPtr]::Zero -or [DateTime]::UtcNow -gt $limit)
            if ($running.MainWindowHandle -eq [IntPtr]::Zero) {
                Dump-RelevantProcesses '9b 0.8.4 startup timeout'
                throw 'Could not open 0.8.4 within 45s for running-app test'
            }
            $runExit = Invoke-Msi '/i' $CandidateMSI '' 'Silent_Takeover_While_084_Running' @(0, 3010) 120
            $oldExited = $running.WaitForExit(15000)
            $oldCode = if ($oldExited) { $running.ExitCode } else { -1 }
            $oldErr = Read-TextShared $oldErrFile
            $oldPanicked = $oldErr -match 'panic:'
            Write-Step "9b legacy 0.8.4 running-app takeover: msiExit=$runExit appExited=$oldExited appExitCode=$oldCode known084ShutdownPanic=$oldPanicked"
            if ($runExit -eq 0) {
                Assert-True $oldExited 'MSI returned 0 while running 0.8.4 process was still alive'
            } else {
                Write-Step '9b legacy 0.8.4 refused to exit cleanly; MSI properly returned 3010 (reboot required)'
            }
        } finally {
            if (-not $running.HasExited) { try { $running.Kill($true) } catch {} }
            $running.Dispose()
        }

        # 9c. Observation: user mistakenly runs old 0.8.4 EXE after 0.9.1 MSI is installed.
        Assert-True (Test-Path -LiteralPath "$defaultUserDir\.msi-managed") '0.9.1 MSI not installed before 9c observation'
        $msiHashBefore = (Get-FileHash "$defaultUserDir\ActaViva.exe").Hash
        Invoke-Proc $Previous084Exe '/S' 'Observe_Legacy_084_Over_MSI'
        $msiHashAfter = (Get-FileHash "$defaultUserDir\ActaViva.exe").Hash
        Dump-AllUninstallEntries 'after Observe_Legacy_084_Over_MSI'
        Write-Step "9c Observed after running old 0.8.4 EXE over Per-User MSI: exeOverwritten=$($msiHashBefore -ne $msiHashAfter), libraryIntact=$(Test-Path "$runHome\settings.json")"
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
