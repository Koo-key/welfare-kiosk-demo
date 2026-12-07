# 주민센터 AI 복지안내 키오스크 - 시작
# 1) AI 중계 프로그램을 켜고  2) 크롬(없으면 엣지)을 키오스크 모드로 엽니다.
$dir  = Split-Path -Parent $MyInvocation.MyCommand.Path
$port = 8787
$line = Get-Content "$dir\settings.ini" -Encoding UTF8 -ErrorAction SilentlyContinue | Where-Object { $_ -match '^\s*port\s*=\s*(\d+)' } | Select-Object -First 1
if ($line -match '(\d+)') { $port = [int]$Matches[1] }
$url  = "http://localhost:$port/"

if (-not (Get-Process welfare-ai-relay -ErrorAction SilentlyContinue)) {
  Start-Process "$dir\welfare-ai-relay.exe" -WorkingDirectory $dir -WindowStyle Hidden
}
# 중계 프로그램이 준비될 때까지 최대 30초 기다림
for ($i = 0; $i -lt 60; $i++) {
  try { Invoke-WebRequest "${url}status?json" -UseBasicParsing -TimeoutSec 2 | Out-Null; break } catch { Start-Sleep -Milliseconds 500 }
}

$browser = @(
  "$env:ProgramFiles\Google\Chrome\Application\chrome.exe",
  "${env:ProgramFiles(x86)}\Google\Chrome\Application\chrome.exe",
  "$env:LOCALAPPDATA\Google\Chrome\Application\chrome.exe",
  "${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe",
  "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe"
) | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1
if (-not $browser) {
  Add-Type -AssemblyName PresentationFramework
  [System.Windows.MessageBox]::Show('크롬이나 엣지를 찾지 못했어요. 크롬을 설치해 주세요.', '키오스크') | Out-Null
  exit 1
}

# 키오스크 전용 프로필(평소 쓰는 크롬과 섞이지 않음). 인쇄는 윈도우 "기본 프린터"로 바로 나감.
$flags = @(
  '--kiosk', '--kiosk-printing',
  "--user-data-dir=`"$dir\browser-profile`"",
  '--no-first-run', '--no-default-browser-check',
  '--disable-session-crashed-bubble', '--disable-features=Translate',
  '--autoplay-policy=no-user-gesture-required',
  '--overscroll-history-navigation=0', '--disable-pinch',
  $url
)
Start-Process $browser -ArgumentList $flags
