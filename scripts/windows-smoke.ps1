$ErrorActionPreference = 'Stop'
$root = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
$env:ACTAVIVA_HOME = Join-Path $root 'library'
$env:ACTAVIVA_VOICEPRINTS = Join-Path $root 'voices'
New-Item $env:ACTAVIVA_HOME -ItemType Directory -Force | Out-Null
$env:MYGO_LOCALE = 'en'
[IO.File]::WriteAllText((Join-Path $env:ACTAVIVA_HOME 'settings.json'), '{"guide":"done","agent_net":"off","languages":true}')
Add-Type -AssemblyName System.Speech
if ([System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers() | Where-Object { $_.Culture.Name -eq 'en-US' }) {
    $env:ACTAVIVA_SYSTEM_WAV = Join-Path $root 'two sentences.wav'
    $env:ACTAVIVA_SYSTEM_MULTIPLE = '1'
    $speaker = New-Object System.Speech.Synthesis.SpeechSynthesizer
    try {
        $format = [System.Speech.AudioFormat.SpeechAudioFormatInfo]::new(16000, 16, 1)
        $speaker.SetOutputToWaveFile((Join-Path $root 'speech.wav'), $format)
        $prompt = [System.Speech.Synthesis.PromptBuilder]::new()
        $prompt.AppendText('I am going to the library.')
        $prompt.AppendBreak([TimeSpan]::FromSeconds(2))
        $prompt.AppendText('The library is open today.')
        $speaker.Speak($prompt)
    } finally { $speaker.Dispose() }
    # Canonical RIFF header. The synthesizer may use an 18-byte fmt chunk.
    python -c "import wave,sys; r=wave.open(sys.argv[1]); w=wave.open(sys.argv[2],'wb'); w.setparams(r.getparams()); w.writeframes(r.readframes(r.getnframes())); w.close()" (Join-Path $root 'speech.wav') $env:ACTAVIVA_SYSTEM_WAV
    if ($LASTEXITCODE) { throw 'Unable to generate speech fixture' }
    go test -count=1 -run '^TestSystemSpeechLive$' -v ./cmd/actaviva
    if ($LASTEXITCODE) { throw 'Offline recognition failed' }
} else { Write-Warning 'en-US not installed; offline recognition not tested' }
$exe = (Resolve-Path 'build/windows-amd64/ActaViva.exe').Path
# Windows PowerShell can lose ExitCode for a short-lived Start-Process
# child. Keep the process handle and distinguish lock contention from errors.
function Test-QueueAccess([int]$Expected) {
    $info = [Diagnostics.ProcessStartInfo]::new($exe, 'process')
    $info.UseShellExecute = $false
    $info.RedirectStandardError = $true
    $child = [Diagnostics.Process]::Start($info)
    try {
        $stderr = $child.StandardError.ReadToEndAsync()
        if (!$child.WaitForExit(30000)) { throw 'Queue check timed out' }
        $message = $stderr.GetAwaiter().GetResult().Trim()
        Write-Host "Queue check exited $($child.ExitCode) $message"
        if ($child.ExitCode -ne $Expected) { throw "Expected exit code $Expected" }
        if ($Expected -eq 1 -and $message -notmatch 'Library in use') { throw 'Expected a busy library' }
    } finally { $child.Dispose() }
}
$app = [Diagnostics.Process]::Start($exe)
$deadline = [DateTime]::UtcNow.AddSeconds(45)
while (!$app.HasExited -and !$app.MainWindowHandle -and [DateTime]::UtcNow -lt $deadline) {
    Start-Sleep -Milliseconds 250
    $app.Refresh()
}
if (!$app.MainWindowHandle) { throw 'No desktop window' }
try { Test-QueueAccess 1 } finally {
    if (!$app.CloseMainWindow() -or !$app.WaitForExit(30000) -or $app.ExitCode -ne 0) {
        throw "Last window did not quit cleanly (exit $($app.ExitCode))"
    }
}
Test-QueueAccess 0
