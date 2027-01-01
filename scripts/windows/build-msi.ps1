# Builds and ICE-validates Windows x64 and ARM64 MSI packages using pinned WiX Toolset 5.0.2.
# Run on windows-2022 after cross-compiling build/windows-amd64 and build/windows-arm64.
param(
    [string]$BinariesRoot = 'build',
    [string]$OutDir = 'build/windows-msi',
    [string]$LogDir = 'build/windows-msi-logs',
    [string]$Version = ''
)
$ErrorActionPreference = 'Stop'

$wixVersion = '5.0.2'
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
if (-not $Version) {
    $about = Get-Content -LiteralPath (Join-Path $repoRoot 'internal\core\about.go') -Raw
    if ($about -match 'const Version = "([^"]+)"') { $Version = $Matches[1] }
    else { throw 'Unable to read Version from internal/core/about.go' }
}

$work = Join-Path ([IO.Path]::GetTempPath()) ("actaviva-wix-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work, $OutDir, $LogDir -Force | Out-Null
$summaryLog = Join-Path $LogDir 'build-msi.log'
$script:CurrentStep = 'init'

function Write-BuildStep([string]$msg) {
    $script:CurrentStep = $msg
    $line = "[build-msi] $msg"
    Write-Host $line
    Add-Content -LiteralPath $summaryLog -Value $line
}

function Invoke-Logged([string]$stepName, [string]$logFileName, [string]$exe, [string[]]$arguments, [switch]$NoThrow) {
    Write-BuildStep $stepName
    $logPath = Join-Path $LogDir $logFileName
    $prevPref = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $output = & $exe @arguments 2>&1 | ForEach-Object { $_.ToString() }
        $exitCode = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prevPref
    }
    if ($output) {
        $output | Set-Content -LiteralPath $logPath -Encoding utf8
        $output | ForEach-Object { Write-Host $_ }
    } else {
        Set-Content -LiteralPath $logPath -Value '(no output)' -Encoding utf8
    }
    Add-Content -LiteralPath $summaryLog -Value "  exit=$exitCode log=$logFileName"
    if ($exitCode -ne 0 -and -not $NoThrow) {
        throw "Step '$stepName' failed with exit code $exitCode (see $logPath)"
    }
    return $exitCode
}

function Invoke-LoggedRetry(
    [string]$stepName,
    [string]$logFileName,
    [string]$exe,
    [string[]]$arguments,
    [int]$MaxAttempts = 3,
    [int]$TimeoutSec = 180,
    [scriptblock]$BeforeRetry = $null
) {
    $logPath = Join-Path $LogDir $logFileName
    $lastErr = ''
    for ($attempt = 1; $attempt -le $MaxAttempts; $attempt++) {
        if ($attempt -gt 1) {
            Write-BuildStep "Retry $attempt/$MaxAttempts for '$stepName' after 5s"
            Start-Sleep -Seconds 5
            if ($BeforeRetry) { & $BeforeRetry }
        }
        Write-BuildStep "$stepName (attempt $attempt/$MaxAttempts, timeout ${TimeoutSec}s)"
        $psi = [Diagnostics.ProcessStartInfo]::new($exe)
        $psi.UseShellExecute = $false
        $psi.RedirectStandardOutput = $true
        $psi.RedirectStandardError = $true
        foreach ($a in $arguments) { [void]$psi.ArgumentList.Add($a) }
        $proc = [Diagnostics.Process]::Start($psi)
        $exitCode = -1
        $combined = ''
        try {
            $outTask = $proc.StandardOutput.ReadToEndAsync()
            $errTask = $proc.StandardError.ReadToEndAsync()
            if (-not $proc.WaitForExit($TimeoutSec * 1000)) {
                try { $proc.Kill($true) } catch {}
                $lastErr = "timed out after ${TimeoutSec}s"
                $combined = "[build-msi] TIMEOUT after ${TimeoutSec}s on attempt $attempt"
            } else {
                $null = [Threading.Tasks.Task]::WaitAll(@($outTask, $errTask), 10000)
                $exitCode = $proc.ExitCode
                $stdOut = if ($outTask.IsCompletedSuccessfully) { $outTask.Result } else { '' }
                $stdErr = if ($errTask.IsCompletedSuccessfully) { $errTask.Result } else { '' }
                $combined = ($stdOut + "`n" + $stdErr).Trim()
                $lastErr = "exit code $exitCode"
            }
        } finally {
            $proc.Dispose()
        }
        if ($combined) {
            $combined | Set-Content -LiteralPath $logPath -Encoding utf8
            Write-Host $combined
        } else {
            Set-Content -LiteralPath $logPath -Value '(no output)' -Encoding utf8
        }
        Add-Content -LiteralPath $summaryLog -Value "  attempt=$attempt exit=$exitCode log=$logFileName"
        if ($exitCode -eq 0) { return 0 }
    }
    throw "Step '$stepName' failed after $MaxAttempts attempts ($lastErr; see $logPath)"
}

try {
    $toolDir = Join-Path $work 'tools'
    Invoke-LoggedRetry "Install pinned WiX CLI $wixVersion" 'dotnet-install-wix.log' `
        'dotnet' @('tool', 'install', '--tool-path', $toolDir, 'wix', '--version', $wixVersion) `
        -MaxAttempts 3 -TimeoutSec 180 -BeforeRetry {
            Remove-Item -LiteralPath $toolDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    $wix = Join-Path $toolDir 'wix.exe'
    Invoke-Logged 'Check WiX CLI version' 'wix-version.log' $wix @('--version')

    foreach ($ext in "WixToolset.UI.wixext/$wixVersion", "WixToolset.Util.wixext/$wixVersion") {
        $safeExt = ($ext -replace '[^a-zA-Z0-9._-]', '_')
        Invoke-LoggedRetry "Add pinned WiX extension $ext" "wix-ext-$safeExt.log" `
            $wix @('extension', 'add', '-g', $ext) -MaxAttempts 3 -TimeoutSec 180
    }

    # Verify Scope="perUserOrMachine" support directly in WiX 5.0.2 with a minimal probe.
    $probeWxs = Join-Path $work 'probe.wxs'
    $probeMsi = Join-Path $work 'probe.msi'
    $probeFile = Join-Path $work 'probe.txt'
    Set-Content -LiteralPath $probeFile -Value 'probe' -Encoding ascii
    @"
<?xml version="1.0" encoding="UTF-8"?>
<Wix xmlns="http://wixtoolset.org/schemas/v4/wxs">
  <Package Name="Probe" Manufacturer="Test" Version="1.0.0"
           UpgradeCode="11111111-2222-3333-4444-555555555555"
           Scope="perUserOrMachine" InstallerVersion="500" Compressed="yes">
    <MediaTemplate EmbedCab="yes" />
    <StandardDirectory Id="ProgramFiles64Folder">
      <Directory Id="INSTALLFOLDER" Name="Probe" />
    </StandardDirectory>
    <Component Id="ProbeComp" Directory="INSTALLFOLDER" Guid="*">
      <File Source="$probeFile" KeyPath="yes" />
    </Component>
  </Package>
</Wix>
"@ | Set-Content -LiteralPath $probeWxs -Encoding utf8
    Invoke-Logged 'Probe Scope=perUserOrMachine in WiX 5.0.2' 'wix-probe.log' `
        $wix @('build', '-arch', 'x64', '-pdbtype', 'none', $probeWxs, '-o', $probeMsi)

    # Convert resources/icon.png into a PNG-compressed Windows ICO (supported Vista+).
    Write-BuildStep 'Generate AppIcon.ico, License.rtf and .msi-managed marker'
    $pngBytes = [IO.File]::ReadAllBytes((Join-Path $repoRoot 'resources\icon.png'))
    $icoPath = Join-Path $work 'AppIcon.ico'
    $ms = New-Object IO.MemoryStream
    $bw = New-Object IO.BinaryWriter($ms)
    $bw.Write([UInt16]0)             # reserved
    $bw.Write([UInt16]1)             # type = ICO
    $bw.Write([UInt16]1)             # image count = 1
    $bw.Write([byte]0)               # width 0 => 256+
    $bw.Write([byte]0)               # height 0 => 256+
    $bw.Write([byte]0)               # colors
    $bw.Write([byte]0)               # reserved
    $bw.Write([UInt16]1)             # planes
    $bw.Write([UInt16]32)            # bit count
    $bw.Write([UInt32]$pngBytes.Length)
    $bw.Write([UInt32]22)            # header (6) + dir entry (16)
    $bw.Write($pngBytes)
    $bw.Flush()
    [IO.File]::WriteAllBytes($icoPath, $ms.ToArray())
    $bw.Dispose()
    $ms.Dispose()

    # Generate minimal RTF license from LICENSE for WixUI_InstallDir.
    $licenseText = (Get-Content -LiteralPath (Join-Path $repoRoot 'LICENSE') -Raw).Replace('\', '\\').Replace('{', '\{').Replace('}', '\}').Replace("`r`n", "`n").Replace("`n", "\par`r`n")
    $licenseRtf = Join-Path $work 'License.rtf'
    [IO.File]::WriteAllText($licenseRtf, "{\rtf1\ansi\deff0{\fonttbl{\f0 Segoe UI;}}\fs20 $licenseText}", [Text.Encoding]::ASCII)

    $msiMarker = Join-Path $work '.msi-managed'
    [IO.File]::WriteAllText($msiMarker, "Managed by Windows Installer.`r`n", [Text.Encoding]::ASCII)

    $wxs = Join-Path $PSScriptRoot 'ActaViva.wxs'
    $targets = @(
        @{ GoArch = 'amd64'; WixArch = 'x64';   UtilCAArch = 'X64'; Label = 'x64' },
        @{ GoArch = 'arm64'; WixArch = 'arm64'; UtilCAArch = 'A64'; Label = 'arm64' }
    )
    $results = [Collections.Generic.List[hashtable]]::new()
    $failures = [Collections.Generic.List[string]]::new()
    foreach ($t in $targets) {
        $binDir = Join-Path $BinariesRoot ("windows-" + $t.GoArch)
        if (-not (Test-Path -LiteralPath (Join-Path $binDir 'ActaViva.exe'))) {
            $msg = "$($t.Label): missing compiled Windows binary in $binDir"
            Write-BuildStep "FAIL: $msg"
            $failures.Add($msg)
            $results.Add(@{ Arch = $t.Label; Build = 'FAIL'; Validate = 'SKIP'; Size = 0 })
            continue
        }
        $outMsi = Join-Path $OutDir ("ActaViva-$Version-windows-$($t.Label).msi")
        $pdbPath = Join-Path $work ("ActaViva-$Version-windows-$($t.Label).wixpdb")

        $buildRc = Invoke-Logged "Build $outMsi (arch=$($t.WixArch))" "wix-build-$($t.Label).log" $wix @(
            'build',
            '-arch', $t.WixArch,
            '-ext', "WixToolset.UI.wixext/$wixVersion",
            '-ext', "WixToolset.Util.wixext/$wixVersion",
            '-d', "Version=$Version",
            '-d', "UtilCAArch=$($t.UtilCAArch)",
            '-d', "BinDir=$((Resolve-Path $binDir).Path)",
            '-d', "IconPath=$icoPath",
            '-d', "LicenseRtf=$licenseRtf",
            '-d', "MSIMarkerPath=$msiMarker",
            '-pdb', $pdbPath,
            $wxs,
            '-o', $outMsi
        ) -NoThrow
        if ($buildRc -ne 0) {
            $failures.Add("$($t.Label): wix build failed (exit $buildRc)")
            $results.Add(@{ Arch = $t.Label; Build = "FAIL($buildRc)"; Validate = 'SKIP'; Size = 0 })
            continue
        }

        $item = Get-Item -LiteralPath $outMsi
        Write-BuildStep "Built $($item.Name) ($($item.Length) bytes)"

        # WiX 5 does not run ICE validation during `wix build`; run `wix msi validate` explicitly.
        # Suppress only ICE61 because Pride Versioning keeps 3-segment versions (e.g. 0.9.1 RC -> 0.9.1 final)
        # so AllowSameVersionUpgrades="yes" is intentional. Every other ICE error fails the build; warnings print.
        # Continue across architectures so both x64 and arm64 are built and validated before summarizing.
        $valRc = Invoke-Logged "ICE validate $outMsi (-sice ICE61)" "wix-validate-$($t.Label).log" $wix @(
            'msi', 'validate',
            '-sice', 'ICE61',
            '-pdb', $pdbPath,
            $outMsi
        ) -NoThrow
        if ($valRc -ne 0) {
            $failures.Add("$($t.Label): wix msi validate failed (exit $valRc)")
            $results.Add(@{ Arch = $t.Label; Build = 'PASS'; Validate = "FAIL($valRc)"; Size = $item.Length })
        } else {
            $results.Add(@{ Arch = $t.Label; Build = 'PASS'; Validate = 'PASS'; Size = $item.Length })
        }
    }

    Write-BuildStep '=== MSI BUILD & VALIDATION SUMMARY ==='
    foreach ($r in $results) {
        Write-BuildStep "  arch=$($r.Arch) build=$($r.Build) validate=$($r.Validate) bytes=$($r.Size)"
    }
    if ($failures.Count -gt 0) {
        throw "MSI build/validation failed: $($failures -join '; ')"
    }
    Write-BuildStep 'ALL MSI BUILDS AND ICE VALIDATIONS SUCCEEDED'
} catch {
    $errMsg = "[build-msi] FAILED at step '$($script:CurrentStep)' (line $($_.InvocationInfo.ScriptLineNumber)): $($_.Exception.Message)"
    Write-Host $errMsg
    Add-Content -LiteralPath $summaryLog -Value $errMsg
    throw
} finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}
