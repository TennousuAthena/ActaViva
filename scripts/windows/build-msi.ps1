# Builds Windows x64 and ARM64 MSI packages using pinned WiX Toolset 5.0.2.
# Run on windows-2022 after cross-compiling build/windows-amd64 and build/windows-arm64.
param(
    [string]$BinariesRoot = 'build',
    [string]$OutDir = 'build/windows-msi',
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
New-Item -ItemType Directory -Path $work, $OutDir -Force | Out-Null
try {
    $toolDir = Join-Path $work 'tools'
    Write-Host "Installing pinned WiX CLI $wixVersion"
    & dotnet tool install --tool-path $toolDir wix --version $wixVersion
    if ($LASTEXITCODE -ne 0) { throw "dotnet tool install wix $wixVersion failed" }
    $wix = Join-Path $toolDir 'wix.exe'
    & $wix --version

    foreach ($ext in "WixToolset.UI.wixext/$wixVersion", "WixToolset.Util.wixext/$wixVersion") {
        Write-Host "Adding pinned WiX extension $ext"
        & $wix extension add -g $ext
        if ($LASTEXITCODE -ne 0) { throw "wix extension add $ext failed" }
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
    Write-Host 'Probing Scope="perUserOrMachine" in WiX 5.0.2'
    & $wix build -arch x64 $probeWxs -o $probeMsi
    if ($LASTEXITCODE -ne 0) { throw 'WiX 5.0.2 Scope="perUserOrMachine" probe FAILED' }
    Write-Host 'Verified: WiX 5.0.2 supports Scope="perUserOrMachine"'

    # Convert resources/icon.png into a PNG-compressed Windows ICO (supported Vista+).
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
        @{ GoArch = 'amd64'; WixArch = 'x64';   Label = 'x64' },
        @{ GoArch = 'arm64'; WixArch = 'arm64'; Label = 'arm64' }
    )
    foreach ($t in $targets) {
        $binDir = Join-Path $BinariesRoot ("windows-" + $t.GoArch)
        if (-not (Test-Path -LiteralPath (Join-Path $binDir 'ActaViva.exe'))) {
            throw "Missing compiled Windows binary in $binDir"
        }
        $outMsi = Join-Path $OutDir ("ActaViva-$Version-windows-$($t.Label).msi")
        Write-Host "Building $outMsi (arch=$($t.WixArch))"
        # Suppress only ICE61 because Pride Versioning keeps 3-segment versions (e.g. 0.9.1 RC -> 0.9.1 final)
        # so AllowSameVersionUpgrades="yes" is intentional. All other ICE checks stay active.
        & $wix build `
            -arch $t.WixArch `
            -sice ICE61 `
            -ext "WixToolset.UI.wixext/$wixVersion" `
            -ext "WixToolset.Util.wixext/$wixVersion" `
            -d "Version=$Version" `
            -d "BinDir=$((Resolve-Path $binDir).Path)" `
            -d "IconPath=$icoPath" `
            -d "LicenseRtf=$licenseRtf" `
            -d "MSIMarkerPath=$msiMarker" `
            $wxs `
            -o $outMsi
        if ($LASTEXITCODE -ne 0) { throw "wix build failed for $($t.Label)" }
        Get-Item -LiteralPath $outMsi | Select-Object Name, Length | Format-Table -AutoSize
    }
} finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}
