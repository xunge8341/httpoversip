$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$Thresholds = if ($args.Count -ge 1) { $args[0] } else { Join-Path $Root 'configs/validation/gate_100_1080p_thresholds.json' }
$DownloadInput = if ($args.Count -ge 2) { $args[1] } else { Join-Path $Root 'artifacts/download_100_1080p' }
$PlaybackInput = if ($args.Count -ge 3) { $args[2] } else { Join-Path $Root 'artifacts/playback_100_1080p' }
$ReportDir = if ($args.Count -ge 4) { $args[3] } else { Join-Path $Root 'artifacts/gate_reports/100_1080p' }
New-Item -ItemType Directory -Force -Path $ReportDir | Out-Null
$thr = Get-Content -Raw -Path $Thresholds | ConvertFrom-Json
$downloadName = if ($thr.download.summary_file) { [string]$thr.download.summary_file } else { 'ladder_summary.json' }
$playbackName = if ($thr.playback.summary_file) { [string]$thr.playback.summary_file } else { 'playback_summary.json' }
$downloadSummary = if (Test-Path $DownloadInput -PathType Container) { Join-Path $DownloadInput $downloadName } else { $DownloadInput }
$playbackSummary = if (Test-Path $PlaybackInput -PathType Container) { Join-Path $PlaybackInput $playbackName } else { $PlaybackInput }
python "$Root/scripts/generate_100_route_gate_report.py" --thresholds $Thresholds --download-summary $downloadSummary --playback-summary $playbackSummary --report-json (Join-Path $ReportDir 'report.json') --report-md (Join-Path $ReportDir 'report.md')
if ($LASTEXITCODE -ne 0) { throw '100-route gate report generation failed' }
Write-Host "100-route gate report written to $ReportDir"
