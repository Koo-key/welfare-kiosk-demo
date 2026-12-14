package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 가짜 장치: printer 면 baud 가 맞을 때만 상태 바이트로 답함. echo 면 받은 걸 그대로 돌려줌. noise 면 아무 바이트나.
type fakeConn struct {
	kind   string
	want   int
	baud   int
	cts    bool
	status byte
	sent   *[][]byte
}

func (c *fakeConn) SetBaud(b int) error { c.baud = b; return nil }
func (c *fakeConn) Query(cmd []byte, _ time.Duration) []byte {
	*c.sent = append(*c.sent, append([]byte(nil), cmd...))
	switch c.kind {
	case "printer":
		if c.baud == c.want {
			if cmd[2] == 4 {
				return []byte{0x12}
			}
			return []byte{c.status}
		}
		return nil
	case "echo":
		return cmd
	case "noise":
		return []byte{0xFF, 0x00, 0x80, 0x41}
	}
	return nil
}
func (c *fakeConn) Signals() (bool, bool) { return c.cts, false }
func (c *fakeConn) Close()                {}

func withFakes(t *testing.T, devs []serialDev, conns map[string]*fakeConn) *[][]byte {
	sent := &[][]byte{}
	ol, oo := listDevs, openConn
	t.Cleanup(func() { listDevs, openConn = ol, oo })
	listDevs = func() []serialDev { return devs }
	openConn = func(p string) (serialConn, error) {
		c, ok := conns[p]
		if !ok {
			return nil, errors.New("다른 프로그램이 쓰는 중")
		}
		c.sent = sent
		return c, nil
	}
	return sent
}

func TestScanFindsPrinter(t *testing.T) {
	devs := []serialDev{{"COM1", `\Device\Serial0`}, {"COM3", `\Device\Serial2`}, {"COM4", `\Device\BthModem0`}, {"COM5", `\Device\Serial4`}, {"COM9", `\Device\USBSER000`}}
	sent := withFakes(t, devs, map[string]*fakeConn{
		"COM1": {kind: "echo"},
		"COM3": {kind: "noise"},
		"COM5": {kind: "printer", want: 38400, cts: true, status: 0x16},
	})
	f, res := scanLocked(PrinterCfg{Port: "COM1", Baud: 19200})
	if f == nil || f.Port != "COM5" || f.Baud != 38400 || f.Flow != "rtscts" || f.Offline {
		t.Fatalf("못 찾음/잘못 찾음: %+v %+v", f, res)
	}
	if len(res) != 4 || !res[2].Skipped || res[2].Kind != "블루투스" {
		t.Fatalf("포트 결과가 이상함: %+v", res)
	}
	for _, s := range *sent {
		if s[0] != 0x10 || s[1] != 0x04 {
			t.Fatalf("상태 요청 말고 다른 걸 보냄: % x", s)
		}
	}
}

func TestScanOfflineNoFlow(t *testing.T) {
	withFakes(t, []serialDev{{"COM7", `\Device\VCP0`}}, map[string]*fakeConn{"COM7": {kind: "printer", want: 9600, status: 0x1E}})
	f, _ := scanLocked(PrinterCfg{Port: "AUTO", Baud: 19200})
	if f == nil || f.Baud != 9600 || f.Flow != "none" || !f.Offline {
		t.Fatalf("%+v", f)
	}
}

func TestScanNothing(t *testing.T) {
	withFakes(t, []serialDev{{"COM1", `\Device\Serial0`}, {"COM2", `\Device\Serial1`}}, map[string]*fakeConn{"COM1": {kind: "echo"}, "COM2": {kind: "noise"}})
	if f, res := scanLocked(PrinterCfg{Baud: 19200}); f != nil || len(res) != 2 || !res[0].Opened {
		t.Fatalf("%+v %+v", f, res)
	}
}

func TestStatusByte(t *testing.T) {
	for _, b := range []byte{0x12, 0x16, 0x1E, 0x32, 0x72} {
		if _, ok := statusByte([]byte{b}); !ok {
			t.Errorf("%02x 는 상태 바이트", b)
		}
	}
	for _, b := range []byte{0x10, 0x04, 0x01, 0x00, 0xFF, 0x13, 0x92, 0x41} {
		if _, ok := statusByte([]byte{b}); ok {
			t.Errorf("%02x 는 상태 바이트 아님", b)
		}
	}
}

func TestAutoPortSave(t *testing.T) {
	var p PrinterCfg
	parsePrinterKey(&p, "printer_port", "auto")
	if p.Port != "AUTO" {
		t.Fatal(p.Port)
	}
	dir := t.TempDir()
	old := baseDir
	baseDir = dir
	t.Cleanup(func() { baseDir = old })
	os.WriteFile(filepath.Join(dir, "settings.ini"), []byte("key = x\r\nprinter_port = auto\r\nprinter_baud = 19200\r\n"), 0o600)
	if err := saveFound(&scanFound{Port: "COM5", Baud: 38400, Flow: "rtscts"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "settings.ini"))
	s := string(b)
	for _, w := range []string{"printer_port = COM5\r\n", "printer_baud = 38400\r\n", "printer_flow = rtscts\r\n", "printer = serial\r\n", "key = x\r\n"} {
		if !strings.Contains(s, w) {
			t.Fatalf("%q 없음:\n%s", w, s)
		}
	}
}
