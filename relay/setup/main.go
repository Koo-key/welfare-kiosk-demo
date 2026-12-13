// 기관 안내 키오스크 설치 프로그램: 안에 넣어 둔 설치 묶음(zip)을 임시 폴더에 풀고 install.ps1 을 실행합니다.
package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed bundle.zip
var bundle []byte

var title = "AI 기관 안내 키오스크 설치 (주민센터·구청·보건소)"
var root = "gigwan-kiosk"
var dest = `C:\gigwan-kiosk`

func say(s string) { fmt.Println(s) }

func pause() {
	say("")
	say("Enter 키를 누르면 이 창이 닫혀요.")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

func extract(dir string) error {
	zr, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if strings.Contains(f.Name, "..") || filepath.IsAbs(name) {
			return fmt.Errorf("zip: insecure file path %q", f.Name)
		}
		p := filepath.Join(dir, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(p)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(w, rc)
		rc.Close()
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func main() {
	say("")
	say("  " + title)
	say("  설치 위치: " + dest)
	say("")
	tmp, err := os.MkdirTemp("", root+"-setup-")
	if err != nil {
		say("임시 폴더를 만들지 못했어요: " + err.Error())
		pause()
		os.Exit(1)
	}
	defer os.RemoveAll(tmp)
	if err := extract(tmp); err != nil {
		say("설치 파일을 풀지 못했어요: " + err.Error())
		pause()
		os.Exit(1)
	}
	ps := filepath.Join(tmp, root, "install.ps1")
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ps)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		say("")
		say("설치 중 문제가 생겼어요: " + err.Error())
		say("이 창을 사진 찍어 보내 주세요. 묶음 파일(zip)의 install.bat 으로도 설치할 수 있어요.")
	}
	pause()
}
