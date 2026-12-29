$ErrorActionPreference = 'Stop'
$root = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
$env:ACTAVIVA_HOME = Join-Path $root 'library'
$env:ACTAVIVA_VOICEPRINTS = Join-Path $root 'voices'
New-Item $env:ACTAVIVA_HOME -ItemType Directory -Force | Out-Null
[IO.File]::WriteAllText((Join-Path $env:ACTAVIVA_HOME 'settings.json'), '{"guide":"done","agent_net":"off"}')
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
$app = Start-Process $exe -PassThru
$deadline = [DateTime]::UtcNow.AddSeconds(45)
while (!$app.HasExited -and !$app.MainWindowHandle -and [DateTime]::UtcNow -lt $deadline) {
    Start-Sleep -Milliseconds 250
    $app.Refresh()
}
if (!$app.MainWindowHandle) { throw 'No desktop window' }
$busy = Start-Process $exe -ArgumentList 'process' -PassThru
if (!$busy.WaitForExit(30000) -or $busy.ExitCode -ne 1) { throw 'Queue was not held before window close' }
if (!$app.CloseMainWindow() -or !$app.WaitForExit(30000) -or $app.ExitCode -ne 0) { throw 'Last window did not quit cleanly' }
$cli = Start-Process $exe -ArgumentList 'process' -PassThru
if (!$cli.WaitForExit(30000) -or $cli.ExitCode -ne 0) { throw 'Queue unavailable after window close' }
