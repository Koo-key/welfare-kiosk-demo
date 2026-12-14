//go:build windows

package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	msCTSOn = 0x10
	msDSROn = 0x20
)

func openSerial(p PrinterCfg) (windows.Handle, error) {
	name, _ := windows.UTF16PtrFromString(`\\.\` + p.Port)
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		if err == windows.ERROR_ACCESS_DENIED {
			return 0, fmt.Errorf("%s 을(를) 다른 프로그램이 쓰고 있어요. 윈도우 프린터(드라이버) 인쇄 대기열이나 다른 프로그램을 닫아 주세요", p.Port)
		}
		return 0, fmt.Errorf("%s 을(를) 열 수 없어요(포트 번호 확인): %v", p.Port, err)
	}
	var d windows.DCB
	d.DCBlength = uint32(unsafe.Sizeof(d))
	if err := windows.GetCommState(h, &d); err != nil {
		windows.CloseHandle(h)
		return 0, fmt.Errorf("%s 설정을 읽지 못했어요: %v", p.Port, err)
	}
	d.BaudRate = uint32(p.Baud)
	d.ByteSize = 8
	d.Parity = 0   // none
	d.StopBits = 0 // 1
	// Flags 비트: 0 fBinary, 2 fOutxCtsFlow, 3 fOutxDsrFlow, 4-5 fDtrControl, 6 fDsrSensitivity,
	// 7 fTXContinueOnXoff, 8 fOutX, 9 fInX, 12-13 fRtsControl, 14 fAbortOnError
	f := uint32(1) // binary
	f |= 1 << 4    // DTR 켜기
	f |= 1 << 12   // RTS 켜기
	switch p.Flow {
	case "rtscts":
		f |= 1 << 2 // 프린터가 CTS 를 내리면 기다림 (DSR 은 보지 않음: 윈도우 '하드웨어'와 다른 점)
	case "dsrdtr":
		f |= 1 << 3
	case "xonxoff":
		f |= 1 << 8
		d.XonChar, d.XoffChar = 0x11, 0x13
		d.XonLim, d.XoffLim = 256, 256
	}
	d.Flags = f
	if err := windows.SetCommState(h, &d); err != nil {
		windows.CloseHandle(h)
		return 0, fmt.Errorf("%s 를 %dbps 로 맞추지 못했어요: %v", p.Port, p.Baud, err)
	}
	// 받을 준비가 안 된 채 오래 막히면 끝내도록: 1바이트당 1ms + 4초
	to := windows.CommTimeouts{ReadIntervalTimeout: 0xFFFFFFFF, WriteTotalTimeoutMultiplier: 1 + 20000/uint32(p.Baud), WriteTotalTimeoutConstant: 4000}
	windows.SetCommTimeouts(h, &to)
	windows.PurgeComm(h, windows.PURGE_TXCLEAR|windows.PURGE_RXCLEAR)
	return h, nil
}

func modem(h windows.Handle) (cts, dsr bool) {
	var st uint32
	if windows.GetCommModemStatus(h, &st) == nil {
		return st&msCTSOn != 0, st&msDSROn != 0
	}
	return false, false
}

func sendSerial(p PrinterCfg, job []byte) (int, error) {
	h, err := openSerial(p)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	time.Sleep(50 * time.Millisecond)
	cts, dsr := modem(h)
	if (p.Flow == "rtscts" && !cts) || (p.Flow == "dsrdtr" && !dsr) {
		// 잠깐 기다렸다 한 번 더 (프린터가 막 켜졌을 때)
		time.Sleep(700 * time.Millisecond)
		if cts, dsr = modem(h); (p.Flow == "rtscts" && !cts) || (p.Flow == "dsrdtr" && !dsr) {
			return 0, errNotReady
		}
	}
	sent := 0
	for sent < len(job) {
		end := sent + 1024
		if end > len(job) {
			end = len(job)
		}
		var n uint32
		chunk := job[sent:end]
		err := windows.WriteFile(h, chunk, &n, nil)
		sent += int(n)
		if err != nil {
			return sent, fmt.Errorf("보내다 멈췄어요: %v", err)
		}
		if int(n) < len(chunk) {
			return sent, fmt.Errorf("프린터가 더 받지 않아요(용지·덮개 확인, 또는 흐름 제어 %s → none 으로 시험)", p.Flow)
		}
	}
	windows.FlushFileBuffers(h)
	return sent, nil
}

func probeSerial(p PrinterCfg) portInfo {
	h, err := openSerial(p)
	if err != nil {
		return portInfo{Error: err.Error()}
	}
	defer windows.CloseHandle(h)
	time.Sleep(50 * time.Millisecond)
	cts, dsr := modem(h)
	return portInfo{Opened: true, CTS: cts, DSR: dsr}
}

// 레지스트리 HARDWARE\DEVICEMAP\SERIALCOMM 의 COM 포트들 (값 이름 = 장치 이름, 값 = COM5)
func listSerialDevices() []serialDev {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DEVICEMAP\SERIALCOMM`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(0)
	var out []serialDev
	for _, n := range names {
		if v, _, err := k.GetStringValue(n); err == nil && strings.HasPrefix(strings.ToUpper(v), "COM") {
			out = append(out, serialDev{Port: strings.ToUpper(strings.TrimSpace(v)), Dev: n})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Port, out[j].Port
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})
	return out
}

func listSerialPorts() []string {
	var out []string
	for _, d := range listSerialDevices() {
		out = append(out, d.Port)
	}
	return out
}

// 자동 찾기용: 흐름 제어 없이 열어 상태 요청을 주고받음
type winConn struct{ h windows.Handle }

func openRaw(port string) (serialConn, error) {
	h, err := openSerial(PrinterCfg{Port: port, Baud: 19200, Flow: "none"})
	if err != nil {
		return nil, err
	}
	return &winConn{h}, nil
}

func (c *winConn) SetBaud(baud int) error {
	var d windows.DCB
	d.DCBlength = uint32(unsafe.Sizeof(d))
	if err := windows.GetCommState(c.h, &d); err != nil {
		return err
	}
	d.BaudRate = uint32(baud)
	d.ByteSize, d.Parity, d.StopBits = 8, 0, 0
	d.Flags = 1 | 1<<4 | 1<<12 // binary, DTR 켜기, RTS 켜기, 흐름 제어 없음
	if err := windows.SetCommState(c.h, &d); err != nil {
		return err
	}
	time.Sleep(30 * time.Millisecond)
	return nil
}

func (c *winConn) Query(cmd []byte, wait time.Duration) []byte {
	windows.PurgeComm(c.h, windows.PURGE_TXCLEAR|windows.PURGE_RXCLEAR)
	ms := uint32(wait / time.Millisecond)
	// 한 바이트라도 오면 바로 돌아오고, 안 오면 wait 뒤에 돌아옴. 쓰기는 0.5초 넘게 막히지 않게
	to := windows.CommTimeouts{ReadIntervalTimeout: 0xFFFFFFFF, ReadTotalTimeoutMultiplier: 0xFFFFFFFF, ReadTotalTimeoutConstant: ms,
		WriteTotalTimeoutConstant: 500}
	windows.SetCommTimeouts(c.h, &to)
	var n uint32
	if windows.WriteFile(c.h, cmd, &n, nil) != nil || int(n) != len(cmd) {
		return nil
	}
	buf := make([]byte, 16)
	if windows.ReadFile(c.h, buf, &n, nil) != nil {
		return nil
	}
	got := append([]byte(nil), buf[:n]...)
	// 뒤따라오는 바이트가 있으면 조금 더 받음
	to.ReadTotalTimeoutConstant = 30
	windows.SetCommTimeouts(c.h, &to)
	if n > 0 && windows.ReadFile(c.h, buf, &n, nil) == nil {
		got = append(got, buf[:n]...)
	}
	return got
}

func (c *winConn) Signals() (bool, bool) { return modem(c.h) }
func (c *winConn) Close()                { windows.CloseHandle(c.h) }
