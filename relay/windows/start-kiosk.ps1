# 주민센터 AI 복지안내 키오스크 - 시작
# 1) AI 중계 프로그램을 켜고  2) 크롬(없으면 엣지)을 키오스크 모드로 엽니다.
# 어디서 멈췄는지 start-kiosk.log 에 남기고, 문제가 있으면 안내 창을 띄웁니다.
$ErrorActionPreference = 'Stop'
$dir = Split-Path -Parent $MyInvocation.MyCommand.Path
$log = Join-Path $dir 'start-kiosk.log'
function L($m) {
  $line = ('{0:yyyy-MM-dd HH:mm:ss} {1}' -f (Get-Date), $m)
  try { Add-Content -Path $log -Value $line -Encoding UTF8 } catch {}
  Write-Host $line
}
function Popup($m) {
  try { Add-Type -AssemblyName PresentationFramework; [System.Windows.MessageBox]::Show($m, '주민센터 키오스크') | Out-Null } catch {}
}
# 윈도우의 앱 실행 제한(S 모드, 스마트 앱 컨트롤) 상태. 서명 없는 프로그램(welfare-ai-relay.exe 등)을 막을 수 있음
function AppControl {
  $p = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\CI\Policy' -ErrorAction SilentlyContinue
  $r = @()
  if ($p -and $p.SkuPolicyRequired -eq 1) { $r += 'S 모드' }
  if ($p -and $p.VerifiedAndReputablePolicyState -eq 1) { $r += '스마트 앱 컨트롤(켜짐)' }
  if ($p -and $p.VerifiedAndReputablePolicyState -eq 2) { $r += '스마트 앱 컨트롤(평가 모드)' }
  return ($r -join ', ')
}
function BlockedMsg($what) {
  $ac = AppControl
  $why = if ($ac) { "이 컴퓨터는 '$ac' 상태라서" } else { '윈도우의 앱 실행 제한(스마트 앱 컨트롤 또는 기관 보안 정책) 때문에' }
  return "$why`n$what 을(를) 실행하지 못했어요. (전자 서명이 없는 프로그램이라 막혀요)`n`n지금은 AI 없이 버튼 안내만으로 키오스크를 열게요.`nAI 사용량 보기도 이 때문에 열리지 않아요.`n`n푸는 법은 설명서(사용설명서.html) '9. 이럴 땐'의`n'애플리케이션 제어 정책에서 이 파일을 차단했습니다' 항목을 봐 주세요."
}
# 프록시 영향을 받지 않도록 웹 요청 대신 포트 연결로 확인
function PortOpen($p) {
  $c = New-Object System.Net.Sockets.TcpClient
  try { $c.Connect('127.0.0.1', $p); return $true } catch { return $false } finally { $c.Close() }
}

try {
  if ((Test-Path $log) -and ((Get-Item $log).Length -gt 200KB)) { Remove-Item $log }
  L '=== 키오스크 시작 ==='
  $ac = AppControl
  if ($ac) { L "윈도우 앱 실행 제한: $ac" }
  $port = 8787
  $line = Get-Content (Join-Path $dir 'settings.ini') -Encoding UTF8 -ErrorAction SilentlyContinue | Where-Object { $_ -match '^\s*port\s*=\s*\d+' } | Select-Object -First 1
  if ($line -match '(\d+)\s*$') { $port = [int]$Matches[1] }

  # 1) AI 중계 프로그램
  $exe = Join-Path $dir 'welfare-ai-relay.exe'
  $relayOk = PortOpen $port
  if ($relayOk) { L "중계 프로그램이 이미 켜져 있음 (포트 $port)" }
  elseif (-not (Test-Path $exe)) {
    L "중계 프로그램 파일 없음: $exe"
    Popup "AI 중계 프로그램 파일(welfare-ai-relay.exe)이 없어요.`n백신이 지웠을 수 있어요. 백신의 '검역소/치료 기록'에서 복원하거나 install.bat 을 다시 실행해 주세요.`n`n지금은 AI 없이(버튼 안내만) 키오스크를 열게요."
  } else {
    L '중계 프로그램 켜는 중'
    $blocked = $false
    try { Start-Process -FilePath $exe -WorkingDirectory $dir -WindowStyle Hidden }
    catch {
      $blocked = $true
      L ('중계 프로그램 실행 실패: ' + $_.Exception.Message)
      Popup (BlockedMsg 'AI 중계 프로그램(welfare-ai-relay.exe)')
    }
    if (-not $blocked) { for ($i = 0; $i -lt 30 -and -not $relayOk; $i++) { Start-Sleep -Milliseconds 500; $relayOk = PortOpen $port } }
    if ($blocked) { }
    elseif ($relayOk) { L '중계 프로그램 켜짐' }
    else {
      $why = ''
      $rl = Join-Path $dir 'relay.log'
      if (Test-Path $rl) { $why = (Get-Content $rl -Encoding UTF8 -Tail 3) -join "`n" }
      L "중계 프로그램이 15초 안에 켜지지 않음. relay.log: $why"
      Popup "AI 중계 프로그램이 켜지지 않았어요.`n백신이나 보안 프로그램이 막았을 수 있어요.`n`n기록: $why`n`n지금은 AI 없이(버튼 안내만) 키오스크를 열게요. 이 창을 사진 찍어 보내 주세요."
    }
  }
  if ($relayOk) { $url = "http://localhost:$port/" }
  else { $url = 'file:///' + ((Join-Path $dir 'web\index.html') -replace '\\', '/') }
  L "열 주소: $url"

  # 2) 브라우저: settings.ini 의 browser = chrome(기본) / edge. 엣지에는 한국어 남자 목소리(InJoon)가 있음
  $want = 'chrome'
  $bl = Get-Content (Join-Path $dir 'settings.ini') -Encoding UTF8 -ErrorAction SilentlyContinue | Where-Object { $_ -match '^\s*browser\s*=' } | Select-Object -First 1
  if ($bl -match '=\s*(\S+)') { if ($Matches[1].ToLower() -in @('edge', 'msedge', '엣지')) { $want = 'edge' } }
  $chromes = @(
    "$env:ProgramFiles\Google\Chrome\Application\chrome.exe",
    "${env:ProgramFiles(x86)}\Google\Chrome\Application\chrome.exe",
    "$env:LOCALAPPDATA\Google\Chrome\Application\chrome.exe"
  )
  $edges = @(
    "${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe",
    "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe"
  )
  $order = if ($want -eq 'edge') { $edges + $chromes } else { $chromes + $edges }
  L "원하는 브라우저: $want"
  $browser = $order | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1
  if (-not $browser) {
    L '크롬·엣지를 찾지 못함'
    Popup '크롬이나 엣지를 찾지 못했어요. 크롬을 설치한 뒤 다시 눌러 주세요.'
    exit 1
  }
  L "브라우저: $browser"

  # 키오스크 전용 프로필(평소 쓰는 크롬과 섞이지 않음). 인쇄는 윈도우 "기본 프린터"로 바로 나감.
  # 크롬과 엣지는 프로필을 따로 씀(같은 폴더를 쓰면 꼬임). 그래서 엣지로 바꾸면 직원 설정·통계를 '설정 파일'로 옮겨야 함
  $profileDir = Join-Path $dir 'browser-profile'
  if ($browser -like '*msedge.exe') { $profileDir = Join-Path $dir 'browser-profile-edge' }
  $flags = @(
    '--kiosk', '--kiosk-printing',
    "--user-data-dir=`"$profileDir`"",
    '--no-first-run', '--no-default-browser-check',
    '--disable-session-crashed-bubble', '--disable-features=Translate',
    '--autoplay-policy=no-user-gesture-required',
    '--overscroll-history-navigation=0', '--disable-pinch',
    $url
  )
  Start-Process -FilePath $browser -ArgumentList $flags
  L '브라우저 실행함'

  # 5초 뒤에도 키오스크 브라우저가 떠 있는지 확인
  Start-Sleep -Seconds 5
  $name = [IO.Path]::GetFileNameWithoutExtension($browser)
  $alive = Get-CimInstance Win32_Process -Filter "Name='$name.exe'" -ErrorAction SilentlyContinue |
    Where-Object { $_.CommandLine -like '*browser-profile*' }
  if ($alive) { L '브라우저 떠 있음 - 정상' }
  else {
    L '브라우저가 5초 안에 꺼짐'
    Popup "키오스크 화면(브라우저)이 켜졌다가 바로 꺼졌어요.`n기관 보안 정책이 크롬의 키오스크 모드를 막았을 수 있어요.`n`nC:\welfare-kiosk\start-kiosk.log 파일을 보내 주세요."
  }
} catch {
  L ('오류: ' + $_.Exception.Message)
  if ($_.Exception.Message -match '차단|block|policy|정책') { Popup (BlockedMsg '키오스크에 필요한 프로그램') }
  else { Popup ("키오스크를 시작하다 문제가 생겼어요.`n`n" + $_.Exception.Message + "`n`n이 창을 사진 찍어 보내 주세요.") }
}
