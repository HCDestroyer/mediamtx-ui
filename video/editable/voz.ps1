Add-Type -AssemblyName System.Speech
$s = New-Object System.Speech.Synthesis.SpeechSynthesizer
$s.SelectVoice('Microsoft Helena Desktop')
$s.Rate = 0
$lines = @{
 v1 = 'Nodo. La televisión en vivo, en la palma de tu mano.'
 v2 = 'Todos tus canales favoritos, deportes, películas y series, transmitiendo en directo.'
 v3 = 'En tu celular, tablet, tevé o computadora.'
 v4 = 'Rápido, fluido y sin interrupciones.'
 v5 = 'Descarga Nodo. Tu mundo, conectado.'
}
foreach ($k in $lines.Keys) {
  $s.SetOutputToWaveFile("$PSScriptRoot\$k.wav")
  $s.Speak($lines[$k])
}
$s.Dispose()
