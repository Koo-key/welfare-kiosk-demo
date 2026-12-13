# 기관 안내 키오스크 설치 프로그램(exe)

설치 묶음(zip)을 안에 넣은 콘솔 프로그램입니다. 실행하면 임시 폴더에 풀고 `install.ps1` 을 실행합니다.

```bash
cp 기관안내키오스크_설치묶음.zip bundle.zip
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o 기관안내키오스크_설치.exe .
# 세로형
cp 세로형_기관안내키오스크_설치묶음.zip bundle.zip
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X 'main.title=AI 기관 안내 키오스크 (세로형) 설치' -X main.root=gigwan-kiosk-v -X 'main.dest=C:\gigwan-kiosk-v'" -o 세로형_기관안내키오스크_설치.exe .
```

묶음 안의 `gigwan-ai-relay.exe` 는 `relay/` 를 그대로 빌드한 것이고, `settings.example.ini` 만 기관용(포트 8790/8791, C:\gigwan-kiosk) 파일로 바꿔 넣습니다.
