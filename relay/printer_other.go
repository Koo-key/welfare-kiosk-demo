//go:build !windows

package main

import (
	"fmt"
	"os"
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

func listSerialPorts() []string { return nil }
