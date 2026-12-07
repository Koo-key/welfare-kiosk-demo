# 주민센터 AI 복지안내 키오스크 - 설치 (install.bat 이 이 파일을 실행합니다)
$ErrorActionPreference = 'Stop'
$src  = Split-Path -Parent $MyInvocation.MyCommand.Path
$dest = 'C:\welfare-kiosk'

function Say($t, $c = 'White') { Write-Host $t -ForegroundColor $c }
Say ''
Say '=== 주민센터 AI 복지안내 키오스크 설치 ===' 'Cyan'
Say "설치 위치: $dest"
Say ''

try {
  # 1) 켜져 있던 중계 프로그램 끄기 (새 버전으로 바꾸기 위해)
  Get-Process welfare-ai-relay, whisper-server -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep -Milliseconds 500

  # 2) 파일 복사 (settings.ini, usage.txt 는 이미 있으면 그대로 둠 = 키 보존)
  New-Item -ItemType Directory -Force -Path $dest, "$dest\web" | Out-Null
  Copy-Item "$src\welfare-ai-relay.exe" $dest -Force
  Copy-Item "$src\start-kiosk.ps1" $dest -Force
  Copy-Item "$src\settings.example.ini" $dest -Force
  Copy-Item "$src\web\*" "$dest\web" -Recurse -Force
  Get-ChildItem $src -Filter '*.html' | Copy-Item -Destination $dest -Force
  Copy-Item "$src\uninstall.bat", "$src\uninstall.ps1", "$src\start-kiosk-check.bat", "$src\install-stt.ps1", "$src\install-stt.bat" $dest -Force
  # 이 컴퓨터 안 음성 인식 프로그램 (모델 파일은 아래 6번에서 받음, 이미 받은 모델은 그대로)
  New-Item -ItemType Directory -Force -Path "$dest\stt" | Out-Null
  Copy-Item "$src\stt\whisper-server.exe", "$src\stt\LICENSE-whisper.cpp.txt" "$dest\stt" -Force
  # 인터넷에서 받은 파일 표시를 지워 실행할 때마다 경고가 뜨지 않게
  Get-ChildItem $dest -Recurse -File | Unblock-File -ErrorAction SilentlyContinue
  # 캐릭터 그림 폴더: 이미 넣은 PNG 는 지우지 않고 안내 글만 새로
  New-Item -ItemType Directory -Force -Path "$dest\캐릭터" | Out-Null
  if (Test-Path "$src\캐릭터") { Copy-Item "$src\캐릭터\*.txt" "$dest\캐릭터" -Force -ErrorAction SilentlyContinue }
  if (-not (Test-Path "$dest\settings.ini")) {
    Copy-Item "$src\settings.example.ini" "$dest\settings.ini"
    Say '설정 파일(settings.ini)을 새로 만들었어요.' 'Green'
  } else {
    Say '기존 설정 파일(settings.ini)은 그대로 두었어요. (API 키 유지)' 'Green'
    # 새 버전에서 생긴 설정 줄(예: admin_pin, browser, stt)이 없으면 설명과 함께 맨 아래에 붙임. 이미 있는 줄·값은 건드리지 않음
    $have = @{}
    foreach ($l in (Get-Content "$dest\settings.ini" -Encoding UTF8)) { if ($l -match '^\s*([A-Za-z_]+)\s*=') { $have[$Matches[1].ToLower()] = $true } }
    $add = New-Object System.Collections.Generic.List[string]
    $buf = New-Object System.Collections.Generic.List[string]
    $names = @()
    foreach ($l in (Get-Content "$src\settings.example.ini" -Encoding UTF8)) {
      if ($l -match '^\s*$') { $buf.Clear(); continue }
      if ($l -match '^\s*([A-Za-z_]+)\s*=') {
        $k = $Matches[1].ToLower()
        if (-not $have.ContainsKey($k)) { $add.Add(''); $add.AddRange($buf); $add.Add($l); $names += $k }
        $buf.Clear(); continue
      }
      $buf.Add($l)
    }
    if ($add.Count -gt 0) {
      $text = "`r`n# ── 새 버전에서 추가된 설정 ($(Get-Date -Format 'yyyy-MM-dd')) ──" + (($add | ForEach-Object { "`r`n$_" }) -join '') + "`r`n"
      [System.IO.File]::AppendAllText("$dest\settings.ini", $text, (New-Object System.Text.UTF8Encoding $false))
      Say ("설정 파일에 새 설정 줄을 덧붙였어요: " + ($names -join ', ')) 'Green'
    }
  }

  # 윈도우 앱 실행 제한(S 모드, 스마트 앱 컨트롤)이 켜져 있으면 서명 없는 중계 프로그램이 막힘 → 미리 알림
  $cip = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\CI\Policy' -ErrorAction SilentlyContinue
  if ($cip -and $cip.SkuPolicyRequired -eq 1) { Say '주의: 이 컴퓨터는 S 모드예요. AI 중계 프로그램이 실행되지 않아요. 설명서 9번을 봐 주세요.' 'Yellow' }
  if ($cip -and ($cip.VerifiedAndReputablePolicyState -eq 1 -or $cip.VerifiedAndReputablePolicyState -eq 2)) { Say '주의: 스마트 앱 컨트롤이 켜져 있어요. AI 중계 프로그램이 막힐 수 있어요. 설명서 9번을 봐 주세요.' 'Yellow' }

  # 3) 바로가기 만들기
  $ws = New-Object -ComObject WScript.Shell
  $ps = "$env:WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe"
  $startArgs = "-NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$dest\start-kiosk.ps1`""
  function Link($path, $target, $arguments, $icon) {
    $l = $ws.CreateShortcut($path); $l.TargetPath = $target; $l.Arguments = $arguments
    $l.WorkingDirectory = $dest; if ($icon) { $l.IconLocation = $icon }; $l.Save()
  }
  $desk = [Environment]::GetFolderPath('Desktop')
  Link "$desk\키오스크 시작.lnk"  $ps $startArgs "$env:WINDIR\System32\shell32.dll,137"
  Link "$desk\AI 설정 열기.lnk"   "$env:WINDIR\notepad.exe" "`"$dest\settings.ini`"" "$env:WINDIR\System32\shell32.dll,70"
  Link "$desk\캐릭터 폴더 열기.lnk" "$env:WINDIR\explorer.exe" "`"$dest\캐릭터`"" "$env:WINDIR\System32\shell32.dll,3"
  Set-Content -Path "$desk\AI 사용량 보기.url" -Value "[InternetShortcut]`r`nURL=http://localhost:8787/status" -Encoding ASCII
  Say '바탕화면에 [키오스크 시작] [AI 설정 열기] [AI 사용량 보기] [캐릭터 폴더 열기] 를 만들었어요.' 'Green'

  # 4) 윈도우 켤 때 자동 시작
  $startup = [Environment]::GetFolderPath('Startup')
  $ans = Read-Host '윈도우를 켤 때마다 키오스크를 자동으로 시작할까요? (Y=예 / N=아니요, 그냥 Enter=예)'
  if ($ans -notmatch '^[nNㅜ]') {
    Link "$startup\주민센터 키오스크 시작.lnk" $ps $startArgs "$env:WINDIR\System32\shell32.dll,137"
    Say '자동 시작을 켰어요.' 'Green'
  } else {
    Remove-Item "$startup\주민센터 키오스크 시작.lnk" -ErrorAction SilentlyContinue
    Say '자동 시작은 켜지 않았어요.' 'Yellow'
  }

  # 5) 화면이 꺼지거나 절전 모드로 들어가지 않게 (전원 연결 시)
  $ans = Read-Host '키오스크 화면이 꺼지지 않게 절전 기능을 끌까요? (Y/N, 그냥 Enter=예)'
  if ($ans -notmatch '^[nNㅜ]') {
    powercfg /change monitor-timeout-ac 0 | Out-Null
    powercfg /change standby-timeout-ac 0 | Out-Null
    Say '전원 연결 상태에서 화면 끄기·절전을 껐어요.' 'Green'
  }

  # 6) 이 컴퓨터 안 음성 인식을 쓸 때(stt = browser·off 가 아닐 때) 모델 받기 (실패해도 설치는 계속. 나중에 install-stt.bat 으로 다시)
  Get-ChildItem $dest -Recurse -File | Unblock-File -ErrorAction SilentlyContinue
  $ini = Get-Content "$dest\settings.ini" -Encoding UTF8
  if (-not ($ini -match '^\s*stt\s*=\s*(browser|chrome|google|off|no)\s*$')) {
    & "$env:WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File "$dest\install-stt.ps1" -Src $src
    if ($LASTEXITCODE -ne 0) { Say '음성 인식 모델은 나중에 C:\welfare-kiosk\install-stt.bat 으로 다시 받을 수 있어요.' 'Yellow' }
  }

  Say ''
  Say '설치가 끝났어요!' 'Cyan'
  Say '이제 메모장이 열리면 api_key = 뒤에 API 키를 붙여 넣고 저장(Ctrl+S)한 다음 닫아 주세요.' 'Yellow'
  Say '그다음 바탕화면의 [키오스크 시작] 을 더블클릭하면 됩니다. (키오스크 끄기: Alt + F4)'
  Start-Process "$env:WINDIR\notepad.exe" "`"$dest\settings.ini`""
} catch {
  Say ''
  Say ('설치 중 문제가 생겼어요: ' + $_.Exception.Message) 'Red'
  Say '이 화면을 사진으로 찍어 개발 담당자에게 보내 주세요.' 'Red'
}
