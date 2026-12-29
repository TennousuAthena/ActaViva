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
    # Multiple mode raises one completion at EOF. The delegates run on
    # SAPI threads, which do not have a PowerShell runspace.
    Add-Type -ReferencedAssemblies @('System.dll', [System.Speech.Recognition.SpeechRecognitionEngine].Assembly.Location) -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Speech.Recognition;
using System.Threading;
public static class FileDictation {
    public sealed class Phrase { public double start, end; public string text; }
    public static Phrase[] Read(RecognizerInfo info, string path) {
        var phrases = new List<Phrase>();
        using (var done = new ManualResetEvent(false))
        using (var engine = new SpeechRecognitionEngine(info)) {
            engine.LoadGrammar(new DictationGrammar());
            engine.SetInputToWaveFile(path);
            engine.InitialSilenceTimeout = TimeSpan.Zero;
            engine.BabbleTimeout = TimeSpan.Zero;
            RecognizeCompletedEventArgs completion = null;
            engine.SpeechRecognized += delegate(object sender, SpeechRecognizedEventArgs e) {
                var result = e.Result;
                if (String.IsNullOrWhiteSpace(result.Text) || result.Audio == null) return;
                var start = result.Audio.AudioPosition.TotalSeconds;
                phrases.Add(new Phrase {start = start, end = start + result.Audio.Duration.TotalSeconds, text = result.Text});
            };
            engine.RecognizeCompleted += delegate(object sender, RecognizeCompletedEventArgs e) {
                completion = e;
                done.Set();
            };
            engine.RecognizeAsync(RecognizeMode.Multiple);
            done.WaitOne();
            if (completion.Error != null) throw completion.Error;
            if (completion.Cancelled) throw new OperationCanceledException();
            if (!completion.InputStreamEnded) throw new InvalidOperationException("Dictation ended before EOF");
            return phrases.ToArray();
        }
    }
}
'@
    foreach ($part in [FileDictation]::Read($info, $env:ACTAVIVA_SPEECH_FILE)) { $segments.Add($part) }
}
[Console]::Write((@{status='ready';segments=$segments.ToArray()} | ConvertTo-Json -Compress -Depth 4))
