# 주민센터 AI 복지안내 키오스크 - 바로가기·자동 시작 지우기
Get-Process welfare-ai-relay, whisper-server -ErrorAction SilentlyContinue | Stop-Process -Force
$d = [Environment]::GetFolderPath('Desktop'); $s = [Environment]::GetFolderPath('Startup')
Remove-Item "$s\주민센터 키오스크 시작.lnk", "$d\키오스크 시작.lnk", "$d\AI 설정 열기.lnk", "$d\AI 사용량 보기.url", "$d\캐릭터 폴더 열기.lnk" -ErrorAction SilentlyContinue
Write-Host '바로가기와 자동 시작을 지웠어요.'
Write-Host '프로그램과 설정(API 키)까지 완전히 지우려면 C:\welfare-kiosk 폴더를 지우세요.'
