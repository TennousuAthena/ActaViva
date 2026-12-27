$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Speech
$locale = $env:ACTAVIVA_SPEECH_LOCALE
if (!$locale) { $locale = [Globalization.CultureInfo]::CurrentUICulture.Name }
$installed = [System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers()
$info = $installed | Where-Object { $_.Culture.Name -eq $locale } | Select-Object -First 1
if (!$info -and $locale -like 'en-*') {
    $info = $installed | Where-Object { $_.Culture.TwoLetterISOLanguageName -eq 'en' } | Select-Object -First 1
}
if (!$info) {
    [Console]::Write((@{status='missing'} | ConvertTo-Json -Compress))
    exit 0
}
$segments = [System.Collections.Generic.List[object]]::new()
if ($env:ACTAVIVA_SPEECH_FILE) {
    $engine = [System.Speech.Recognition.SpeechRecognitionEngine]::new($info)
    try {
        $engine.LoadGrammar([System.Speech.Recognition.DictationGrammar]::new())
        $engine.SetInputToWaveFile($env:ACTAVIVA_SPEECH_FILE)
        $engine.InitialSilenceTimeout = [TimeSpan]::Zero
        $engine.BabbleTimeout = [TimeSpan]::Zero
        while ($null -ne ($result = $engine.Recognize())) {
            if (!$result.Text -or !$result.Audio) { continue }
            $begin = $result.Audio.AudioPosition.TotalSeconds
            $segments.Add(@{start=$begin;end=($begin + $result.Audio.Duration.TotalSeconds);text=$result.Text})
        }
    } finally { $engine.Dispose() }
}
[Console]::Write((@{status='ready';segments=$segments.ToArray()} | ConvertTo-Json -Compress -Depth 4))
