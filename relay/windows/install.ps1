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
  Get-Process welfare-ai-relay -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep -Milliseconds 500

  # 2) 파일 복사 (settings.ini, usage.txt 는 이미 있으면 그대로 둠 = 키 보존)
  New-Item -ItemType Directory -Force -Path $dest, "$dest\web" | Out-Null
  Copy-Item "$src\welfare-ai-relay.exe" $dest -Force
  Copy-Item "$src\start-kiosk.ps1" $dest -Force
  Copy-Item "$src\settings.example.ini" $dest -Force
  Copy-Item "$src\web\*" "$dest\web" -Recurse -Force
  Get-ChildItem $src -Filter '*.html' | Copy-Item -Destination $dest -Force
  Copy-Item "$src\uninstall.bat", "$src\uninstall.ps1", "$src\start-kiosk-check.bat" $dest -Force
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
  }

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
