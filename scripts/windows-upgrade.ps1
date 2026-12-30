# Installs and removes real packages. Never run on a developer workstation.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:UPGRADE_RUNNER -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'A disposable GitHub-hosted Windows runner is required'
}
$old = 'dev.actaviva.app'
$new = 'moe.kiwi.actaviva'
$base = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
$uninstall = "$base\Uninstall"
$run = "$base\Run"
$approval = "$base\Explorer\StartupApproved\Run"
$classes = 'HKCU:\Software\Classes'
$extensions = 'm4a mp3 wav aac flac ogg opus amr caf aiff mp4 mov m4v mkv webm'.Split(' ')
$programs = [Environment]::GetFolderPath('Programs')
$desktop = [Environment]::GetFolderPath('DesktopDirectory')
$defaultDir = Join-Path $env:LOCALAPPDATA 'Programs\ActaViva'
$root = Join-Path $env:RUNNER_TEMP ([Guid]::NewGuid().ToString())
$logs = (New-Item -Path 'upgrade-diagnostics' -ItemType Directory -Force).FullName
$shell = New-Object -ComObject WScript.Shell
$env:MYGO_LOCALE = 'en'

function Write-Step([string]$message) {
    Write-Host $message
    Add-Content -LiteralPath "$logs\install.log" -Value $message
}
function Assert-Upgrade([bool]$ok, [string]$check) {
    if (!$ok) { Write-Step "Failed - $check"; throw $check }
}
function Read-Entry($path, $name) {
    $key = Get-Item -LiteralPath $path -ErrorAction SilentlyContinue
    if ($key) { return $key.GetValue($name) }
}
function Get-Registrations {
    Get-ChildItem -LiteralPath $uninstall -ErrorAction SilentlyContinue | Where-Object {
        $_.PSChildName -in @($old, $new) -or $_.GetValue('DisplayName') -eq 'ActaViva'
    }
}
function Get-Shortcuts($directory) {
    Get-ChildItem -LiteralPath $directory -Filter '*ActaViva*.lnk' -Recurse -File
}
function Get-Executables {
    foreach ($path in $defaultDir, $customDir, $wrongDir) {
        if (Test-Path -LiteralPath $path) {
            Get-ChildItem -LiteralPath $path -Recurse -File -Filter ActaViva.exe
        }
    }
}

# NSIS is silent and the uninstaller relaunches from a temporary copy.
# Log the invocation and code, then separately wait for removal on disk.
function Invoke-Setup($file, $arguments, $step, $expected = 0) {
    Write-Step $step
    $info = [Diagnostics.ProcessStartInfo]::new($file, $arguments)
    $info.UseShellExecute = $false
    $child = [Diagnostics.Process]::Start($info)
    try {
        if (!$child.WaitForExit(90000)) { $child.Kill($true); throw 'Installer timed out' }
        Write-Step "Exit $($child.ExitCode), expected $expected"
        Assert-Upgrade ($child.ExitCode -eq $expected) $step
    } finally { $child.Dispose() }
}
function Open-Desktop($id) {
    Write-Step "Open and close $id"
    # The last GUI has exited. Require the new one to open the test library.
    [IO.File]::Delete("$env:ACTAVIVA_HOME\.pipeline.lock")
    $info = [Diagnostics.ProcessStartInfo]::new($exe)
    $info.UseShellExecute = $false
    # Only the app gets a private roaming directory. NSIS must see the real
    # runner's Start Menu for both installation and shortcut removal.
    $info.Environment['APPDATA'] = $config
    $app = [Diagnostics.Process]::Start($info)
    try {
        $limit = [DateTime]::UtcNow.AddSeconds(60)
        do {
            Start-Sleep -Milliseconds 200
            $app.Refresh()
            if ($app.HasExited) { throw "Premature GUI exit $($app.ExitCode)" }
            if ([DateTime]::UtcNow -gt $limit) { throw 'GUI or queue did not start' }
        } until ($app.MainWindowHandle -ne [IntPtr]::Zero -and (Test-Path "$env:ACTAVIVA_HOME\.pipeline.lock"))
        if ($id -eq $new) {
            $log = "$config\ActaViva\logs\actaviva.log"
            $rendered = "window: page rendered pid=$($app.Id)$"
            while (!((Test-Path $log) -and (Select-String -LiteralPath $log -Pattern $rendered -Quiet))) {
                if ($app.HasExited -or [DateTime]::UtcNow -gt $limit) { throw 'No rendered page' }
                Start-Sleep -Milliseconds 200
            }
            Write-Step 'Verified rendered page'
        }
        Start-Sleep -Seconds 1
        Assert-Upgrade ($app.CloseMainWindow() -and $app.WaitForExit(30000)) 'Window did not close'
        Assert-Upgrade ($app.ExitCode -eq 0) 'GUI exit code'
    } finally {
        if (!$app.HasExited) { $app.Kill($true) }
        $app.Dispose()
    }
    Assert-Upgrade (Test-Path "$config\$id\window-state.json") 'Window state missing'
    Assert-Upgrade ((Get-FileHash $probe).Hash -eq $probeHash) 'Library changed'
}
function Test-Installation($id) {
    $registrations = @(Get-Registrations)
    Assert-Upgrade ($registrations.Count -eq 1 -and $registrations[0].PSChildName -eq $id) 'Uninstall registration count or ID'
    $key = "$uninstall\$id"
    Assert-Upgrade ((Read-Entry $key DisplayName) -eq 'ActaViva') 'Display name'
    Assert-Upgrade ((Read-Entry $key InstallLocation) -eq $dir) 'Installation directory'
    Assert-Upgrade ((Read-Entry $key UninstallString) -eq ('"' + $remove + '"')) 'Uninstall command'
    $apps = @(Get-Executables)
    Assert-Upgrade ($apps.Count -eq 1 -and $apps[0].FullName -eq $exe) 'Executable count or path'
    foreach ($where in $programs, $desktop) {
        $links = @(Get-Shortcuts $where)
        Assert-Upgrade ($links.Count -eq 1 -and $links[0].Name -eq 'ActaViva.lnk') 'Shortcut count or name'
        Assert-Upgrade ($shell.CreateShortcut($links[0].FullName).TargetPath -eq $exe) 'Shortcut target'
    }
    foreach ($scheme in 'actaviva', 'jide') {
        Assert-Upgrade ((Read-Entry "$classes\$scheme\shell\open\command" '') -eq ('"' + $exe + '" "%1"')) 'URL handler'
    }
    foreach ($ext in $extensions) {
        $path = "$classes\.$ext\OpenWithProgids"
        Assert-Upgrade ($null -ne (Read-Entry $path "$id.$ext")) "Missing Open With entry for $ext"
        if ($id -eq $new) { Assert-Upgrade ($null -eq (Read-Entry $path "$old.$ext")) "Duplicate Open With entry for $ext" }
    }
}
function Test-Removal {
    Assert-Upgrade (@(Get-Registrations).Count -eq 0) 'Uninstall record left behind'
    Assert-Upgrade (@(Get-Executables).Count -eq 0) 'Application left behind'
    foreach ($where in $programs, $desktop) { Assert-Upgrade (@(Get-Shortcuts $where).Count -eq 0) 'Shortcut left behind' }
    foreach ($id in $old, $new) {
        foreach ($path in $run, $approval) { Assert-Upgrade ($null -eq (Read-Entry $path $id)) 'Login registration left behind' }
        foreach ($ext in $extensions) {
            Assert-Upgrade (!(Test-Path "$classes\$id.$ext")) "File association left behind for $ext"
            Assert-Upgrade ($null -eq (Read-Entry "$classes\.$ext\OpenWithProgids" "$id.$ext")) "Open With entry left behind for $ext"
        }
    }
    foreach ($scheme in 'actaviva', 'jide') { Assert-Upgrade (!(Test-Path "$classes\$scheme")) 'URL handler left behind' }
}

# Only export ActaViva-specific HKCU fields. Never dump the whole Run key,
# user paths, settings, browser state, or raw output from the application.
function Save-Diagnostics {
    $ErrorActionPreference = 'Continue'
    $snapshot = foreach ($id in $old, $new) {
        $key = "$uninstall\$id"
        [ordered]@{
            Identifier = $id
            Registered = Test-Path $key
            DisplayNameMatches = (Read-Entry $key DisplayName) -eq 'ActaViva'
            InstallLocationMatches = (Read-Entry $key InstallLocation) -eq $dir
            UninstallStringMatches = (Read-Entry $key UninstallString) -eq ('"' + $remove + '"')
            RunPresent = $null -ne (Read-Entry $run $id)
            RunMatches = (Read-Entry $run $id) -eq $login
            StartupApproved = @(Read-Entry $approval $id)
            ProgIDs = @($extensions | Where-Object { Test-Path "$classes\$id.$_" })
            OpenWith = @($extensions | Where-Object { $null -ne (Read-Entry "$classes\.$_\OpenWithProgids" "$id.$_") })
        }
    }
    $snapshot | ConvertTo-Json -Depth 5 | Set-Content "$logs\registry.json"
    $folders = @{ default = $defaultDir; custom = $customDir; rejected = $wrongDir; config = $config; menu = $programs; desktop = $desktop }
    $listing = foreach ($folder in $folders.GetEnumerator()) {
        if (!(Test-Path $folder.Value)) { continue }
        Get-ChildItem -LiteralPath $folder.Value -Recurse -File -Force | Where-Object {
            $_.Name -match '^(ActaViva.*\.(exe|lnk)|Uninstall.exe|Sqlitecore.dll|window-state.json|\.mygo-files)$'
        } | ForEach-Object { $folder.Key + '/' + [IO.Path]::GetRelativePath($folder.Value, $_.FullName) }
    }
    $listing | Set-Content "$logs\directories.txt"
}

$previous = (Resolve-Path 'previous/actaviva-setup-0.8.4-amd64.exe').Path
$candidate = @(Get-ChildItem candidate -Recurse -File -Filter 'actaviva-setup-*-amd64.exe')
Assert-Upgrade ($candidate.Count -eq 1) 'Expected one amd64 installer'
foreach ($location in 'default', 'custom') {
    foreach ($mode in 'enabled', 'disabled', 'absent') {
        Write-Step "Test $location installation, login $mode"
        $fixture = "$root\$location-$mode"
        $config = "$fixture\config"
        $customDir = "$fixture\Studio App"
        $wrongDir = "$fixture\Rejected Folder"
        $dir = if ($location -eq 'custom') { $customDir } else { $defaultDir }
        $exe = "$dir\ActaViva.exe"
        $remove = "$dir\Uninstall.exe"
        $login = '"' + $exe + '" --mygo-opened-at-login'
        $env:ACTAVIVA_HOME = "$fixture\library"
        $env:ACTAVIVA_VOICEPRINTS = "$fixture\voices"
        $probe = "$env:ACTAVIVA_HOME\library.probe"
        New-Item -ItemType Directory -Path $env:ACTAVIVA_HOME, $env:ACTAVIVA_VOICEPRINTS, $config -Force | Out-Null
        [IO.File]::WriteAllBytes($probe, [Security.Cryptography.RandomNumberGenerator]::GetBytes(128))
        $probeHash = (Get-FileHash $probe).Hash
        [IO.File]::WriteAllText("$env:ACTAVIVA_HOME\settings.json", '{"guide":"done","agent_net":"off","languages":true,"auto_check_updates":false}')
        try {
            Test-Removal
            $options = if ($location -eq 'custom') { "/S /D=$dir" } else { '/S' }
            Invoke-Setup $previous $options 'Install 0.8.4'
            # /S skips the finish page. Reproduce opting in to its desktop link.
            $shortcut = $shell.CreateShortcut("$desktop\ActaViva.lnk")
            $shortcut.TargetPath = $exe
            $shortcut.Save()
            Test-Installation $old
            $oldHash = (Get-FileHash $exe).Hash
            Open-Desktop $old
            Assert-Upgrade (!(Test-Path "$config\$new")) 'New state already exists'
            $stateFile = "$config\$old\window-state.json"
            $state = Get-Content $stateFile -Raw | ConvertFrom-Json -AsHashtable
            Assert-Upgrade ($state.main.width -gt 0 -and $state.main.height -gt 0) 'Missing original window dimensions'
            $state['upgradeProbe'] = $state.main
            $state | ConvertTo-Json -Depth 5 | Set-Content $stateFile -Encoding utf8NoBOM
            if ($mode -ne 'absent') {
                # Task Manager can disable login without removing the Run value.
                $flag = [byte[]]::new(12)
                $flag[0] = if ($mode -eq 'enabled') { 2 } else { 3 }
                foreach ($path in $run, $approval) {
                    if (!(Test-Path $path)) { New-Item $path -Force | Out-Null }
                }
                New-ItemProperty $run -Name $old -PropertyType String -Value $login -Force | Out-Null
                New-ItemProperty $approval -Name $old -PropertyType Binary -Value $flag -Force | Out-Null
            }
            Invoke-Setup $candidate[0].FullName "/S /D=$wrongDir" 'Reject changed directory' 23
            Test-Installation $old
            Assert-Upgrade (!(Test-Path $wrongDir) -and (Get-FileHash $exe).Hash -eq $oldHash) 'Rejected upgrade modified files'
            Invoke-Setup $candidate[0].FullName '/S' 'Upgrade in place'
            Test-Installation $new
            Assert-Upgrade ((Get-FileHash $exe).Hash -ne $oldHash) 'Executable was not replaced'
            Open-Desktop $new
            Assert-Upgrade (!(Test-Path $stateFile)) 'Old window state still present'
            $after = Get-Content "$config\$new\window-state.json" -Raw | ConvertFrom-Json
            Assert-Upgrade ($after.upgradeProbe.width -eq $state.main.width -and $after.upgradeProbe.height -eq $state.main.height) 'Lost window state'
            foreach ($path in $run, $approval) {
                Assert-Upgrade ($null -eq (Read-Entry $path $old)) 'Old login entry still present'
                if ($mode -eq 'absent') { Assert-Upgrade ($null -eq (Read-Entry $path $new)) 'Login was enabled unexpectedly' }
            }
            if ($mode -ne 'absent') {
                Assert-Upgrade ((Read-Entry $run $new) -eq $login) 'Login command changed'
                Assert-Upgrade (((Read-Entry $approval $new) -join ',') -eq ($flag -join ',')) 'Login approval changed'
            }
            Invoke-Setup $remove '/S' 'Uninstall'
            $deadline = [DateTime]::UtcNow.AddSeconds(60)
            while ((Test-Path $dir) -and [DateTime]::UtcNow -lt $deadline) { Start-Sleep -Milliseconds 250 }
            Assert-Upgrade (!(Test-Path $dir)) 'Install directory remains'
            Test-Removal
            Assert-Upgrade ((Get-FileHash $probe).Hash -eq $probeHash) 'Uninstall changed library'
            Write-Step 'Upgrade and removal verified'
        } catch {
            Write-Step "Failure at line $($_.InvocationInfo.ScriptLineNumber)"
            Save-Diagnostics
            throw
        }
    }
}
Remove-Item $root -Recurse -Force
