#!/usr/bin/env bash
# 윈도우용 설치 묶음(zip) 만들기. 리눅스/맥에서: bash relay/build.sh
# 결과: relay/dist/welfare-kiosk-relay.zip   (API 키는 들어가지 않음)
set -euo pipefail
cd "$(dirname "$0")"
out=dist/welfare-kiosk-relay
rm -rf dist && mkdir -p "$out/web"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o "$out/welfare-ai-relay.exe" .
cp ../index.html "$out/web/index.html"
# 이 컴퓨터 안 음성 인식 (whisper.cpp). 모델 파일은 크기가 커서 넣지 않고 설치 때 받음
bash tools/build-whisper.sh
mkdir -p "$out/stt" && cp tools/whisper-out/whisper-server.exe tools/whisper-out/LICENSE-whisper.cpp.txt "$out/stt/"
if [ -d ../캐릭터 ]; then mkdir -p "$out/캐릭터" && cp ../캐릭터/*.txt "$out/캐릭터/" 2>/dev/null || true; fi
cp settings.example.ini windows/install.bat windows/install.ps1 windows/install-stt.ps1 windows/install-stt.bat windows/start-kiosk.ps1 windows/start-kiosk-check.bat windows/uninstall.bat windows/uninstall.ps1 "$out/"
python3 tools/md2html.py 사용설명서.md "$out/사용설명서.html"
# settings.example.ini 는 윈도우 메모장용 줄바꿈으로
python3 -c "import sys;p=sys.argv[1];s=open(p,encoding='utf-8').read().replace('\r\n','\n');open(p,'w',encoding='utf-8',newline='').write(s.replace('\n','\r\n'))" "$out/settings.example.ini"
grep -rIlE "sk-[A-Za-z0-9_-]{20,}|AIza[0-9A-Za-z_-]{30,}" "$out" && { echo "키로 보이는 글자가 들어 있어요. 중단"; exit 1; } || true
(cd dist && python3 -c "
import zipfile,os
z=zipfile.ZipFile('welfare-kiosk-relay.zip','w',zipfile.ZIP_DEFLATED)
for r,_,fs in os.walk('welfare-kiosk-relay'):
    for f in fs: z.write(os.path.join(r,f))
z.close()")
ls -la dist
