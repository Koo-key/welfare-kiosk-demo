//go:build !windows

package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 윈도우가 아닌 곳(시험용): printer_port 를 파일(/dev/... 또는 RELAY_PRINT_FILE)로 보고 그대로 씀
func portPath(p PrinterCfg) string {
	if f := os.Getenv("RELAY_PRINT_FILE"); f != "" {
		return f
	}
	return p.Port
}

func sendSerial(p PrinterCfg, job []byte) (int, error) {
	f, err := os.OpenFile(portPath(p), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("%s 을(를) 열 수 없어요: %v", p.Port, err)
	}
	defer f.Close()
	n, err := f.Write(job)
	return n, err
}

func probeSerial(p PrinterCfg) portInfo {
	if _, err := os.Stat(portPath(p)); err != nil {
		return portInfo{Error: err.Error()}
	}
	return portInfo{Opened: true, CTS: true, DSR: true}
}

func listSerialPorts() []string {
	var out []string
	for _, d := range listSerialDevices() {
		out = append(out, d.Port)
	}
	return out
}

// 윈도우가 아닌 곳에서는 실제 포트를 뒤지지 않음. 화면 시험용으로 RELAY_FAKE_SCAN="COM3:quiet,COM5:printer@38400" 처럼 가짜 포트를 줄 수 있음
func fakeScan() map[string]string {
	m := map[string]string{}
	for _, x := range strings.Split(os.Getenv("RELAY_FAKE_SCAN"), ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(x), ":"); ok {
			m[strings.ToUpper(k)] = v
		}
	}
	return m
}

func listSerialDevices() []serialDev {
	var out []serialDev
	for k := range fakeScan() {
		out = append(out, serialDev{Port: k, Dev: `\Device\Serial` + k})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

type fakePort struct {
	want, baud int
}

func (f *fakePort) SetBaud(b int) error { f.baud = b; return nil }
func (f *fakePort) Query(cmd []byte, w time.Duration) []byte {
	time.Sleep(w / 4)
	if f.want > 0 && f.baud == f.want {
		return []byte{0x12}
	}
	return nil
}
func (f *fakePort) Signals() (bool, bool) { return f.want > 0, false }
func (f *fakePort) Close()                {}

func openRaw(port string) (serialConn, error) {
	v, ok := fakeScan()[strings.ToUpper(port)]
	if !ok || v == "busy" {
		return nil, fmt.Errorf("%s 을(를) 열 수 없어요", port)
	}
	fp := &fakePort{}
	if b, ok := strings.CutPrefix(v, "printer@"); ok {
		fp.want, _ = strconv.Atoi(b)
	}
	return fp, nil
}
