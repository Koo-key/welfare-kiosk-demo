// 영수증 프린터 자동 찾기
//
// 다른 기관에 설치할 때 포트·속도를 하나하나 맞추지 않도록, 이 컴퓨터의 COM 포트(본체 시리얼, USB 가상 COM)를
// 차례로 열어 흔한 속도(19200·9600·38400·115200·57600)로 ESC/POS 상태 요청(DLE EOT 1)을 보내 봅니다.
// 영수증 프린터는 이 요청에 정해진 모양의 1바이트(0xx1xx10)로 답하므로, 답이 오면 그 포트·속도가 프린터입니다.
//
//   - 보내는 것은 상태 요청 3바이트뿐이고 종이는 나오지 않아요(속도가 틀린 순간 프린터가 깨진 글자 한두 개를 찍을 수는 있음).
//
//   - 블루투스 포트는 열 때 오래 멈출 수 있어 건너뜀. 다른 프로그램이 쓰는 포트도 건너뜀.
//
//   - 상태 요청에 답하지 않는 프린터는 시험 화면에서 '글자 시험'을 포트마다 하나씩 보내 직원이 고름(printer_test.html).
//
//   - POST /printer/scan {"save":true} → {"found":{"port":"COM5","baud":19200,"flow":"rtscts",...},"ports":[...]}
//
//   - settings.ini 의 printer_port = auto 이면 중계 프로그램이 켜질 때(그리고 첫 출력 때) 스스로 찾아 저장해요.
package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 열린 시리얼 포트 (printer_windows.go / printer_other.go 에서 만듦)
type serialConn interface {
	SetBaud(baud int) error                      // 8비트·패리티 없음·흐름 제어 없음(DTR·RTS 켜 둠)
	Query(cmd []byte, wait time.Duration) []byte // 받은 것 비우고 cmd 보낸 뒤 wait 동안 답을 기다림
	Signals() (cts, dsr bool)
	Close()
}

type serialDev struct {
	Port string // COM5
	Dev  string // \Device\Serial0, \Device\USBSER000 …
}

// 시험에서 바꿔 끼울 수 있게 변수로
var (
	listDevs = listSerialDevices
	openConn = openRaw
)

type scanPort struct {
	Port    string `json:"port"`
	Kind    string `json:"kind"`
	Opened  bool   `json:"opened"`
	CTS     bool   `json:"cts"`
	DSR     bool   `json:"dsr"`
	Skipped bool   `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
}

type scanFound struct {
	Port    string `json:"port"`
	Baud    int    `json:"baud"`
	Flow    string `json:"flow"`
	Offline bool   `json:"offline"` // 덮개 열림·오류 등으로 지금은 못 찍는 상태
	NoPaper bool   `json:"no_paper"`
}

var dleEOT1 = []byte{0x10, 0x04, 0x01}
var dleEOT4 = []byte{0x10, 0x04, 0x04}

// ESC/POS 상태 바이트: 비트 7=0, 비트 4=1, 비트 1=1, 비트 0=0
func statusByte(resp []byte) (byte, bool) {
	for _, b := range resp {
		if b&0x93 == 0x12 {
			return b, true
		}
	}
	return 0, false
}

// 장치 이름으로 종류 짐작
func devKind(dev string) string {
	d := strings.ToLower(dev)
	switch {
	case strings.Contains(d, "bth") || strings.Contains(d, "bluetooth"):
		return "블루투스"
	case strings.Contains(d, "usb") || strings.Contains(d, "vcp") || strings.Contains(d, "prolific") || strings.Contains(d, "slab") ||
		strings.Contains(d, "ch34") || strings.Contains(d, "ftdi") || strings.Contains(d, "cp210"):
		return "USB"
	case strings.Contains(d, "serial"):
		return "본체 포트"
	}
	return "기타"
}

func scanBauds(first int) []int {
	out := []int{}
	for _, b := range append([]int{first}, 19200, 9600, 38400, 115200, 57600) {
		dup := false
		for _, x := range out {
			dup = dup || x == b
		}
		if !dup && b > 0 {
			out = append(out, b)
		}
	}
	return out
}

// 한 포트를 여러 속도로 물어봄
func scanOne(dev serialDev, bauds []int) (scanPort, *scanFound) {
	sp := scanPort{Port: dev.Port, Kind: devKind(dev.Dev)}
	if sp.Kind == "블루투스" {
		sp.Skipped, sp.Error = true, "블루투스 포트라 건너뜀"
		return sp, nil
	}
	c, err := openConn(dev.Port)
	if err != nil {
		sp.Error = err.Error()
		return sp, nil
	}
	defer c.Close()
	sp.Opened = true
	for _, b := range bauds {
		if c.SetBaud(b) != nil {
			continue
		}
		if _, ok := statusByte(c.Query(dleEOT1, 300*time.Millisecond)); !ok {
			continue
		}
		// 우연이 아닌지 한 번 더
		st, ok := statusByte(c.Query(dleEOT1, 400*time.Millisecond))
		if !ok {
			continue
		}
		f := &scanFound{Port: dev.Port, Baud: b, Flow: "none", Offline: st&0x08 != 0}
		if pb, ok := statusByte(c.Query(dleEOT4, 300*time.Millisecond)); ok {
			f.NoPaper = pb&0x60 != 0
		}
		sp.CTS, sp.DSR = c.Signals()
		if sp.CTS {
			f.Flow = "rtscts" // 프린터가 CTS 로 '받을 준비' 신호를 주면 그걸 따름 (넘침 방지)
		}
		return sp, f
	}
	sp.CTS, sp.DSR = c.Signals()
	return sp, nil
}

// 모든 포트 찾기. printMu 를 잡은 채로 부름
func scanLocked(cur PrinterCfg) (*scanFound, []scanPort) {
	devs := listDevs()
	// 지금 설정된 포트부터
	for i, d := range devs {
		if strings.EqualFold(d.Port, cur.Port) && i > 0 {
			devs = append([]serialDev{d}, append(devs[:i:i], devs[i+1:]...)...)
			break
		}
	}
	bauds := scanBauds(cur.Baud)
	var res []scanPort
	for _, d := range devs {
		type out struct {
			sp scanPort
			f  *scanFound
		}
		ch := make(chan out, 1)
		go func(d serialDev) { sp, f := scanOne(d, bauds); ch <- out{sp, f} }(d)
		select {
		case o := <-ch:
			res = append(res, o.sp)
			if o.f != nil {
				log.Printf("프린터 자동 찾기: %s %dbps 흐름 %s 에서 찾음 (포트 %d개 중)", o.f.Port, o.f.Baud, o.f.Flow, len(devs))
				return o.f, res
			}
		case <-time.After(10 * time.Second):
			// 장치가 열기에서 멈춤 (블루투스 등). 그 포트는 버려 두고 다음으로
			res = append(res, scanPort{Port: d.Port, Kind: devKind(d.Dev), Skipped: true, Error: "응답 없이 멈춰서 건너뜀"})
		}
	}
	names := []string{}
	for _, r := range res {
		names = append(names, r.Port)
	}
	log.Printf("프린터 자동 찾기: 못 찾음 (살펴본 포트: %s)", strings.Join(names, ", "))
	return nil, res
}

func saveFound(f *scanFound) error {
	_, err := savePrinterValues(map[string]string{"printer": "serial", "printer_port": f.Port, "printer_baud": strconv.Itoa(f.Baud), "printer_flow": f.Flow})
	if err == nil {
		log.Printf("프린터 설정 저장(자동 찾기): %s %d %s", f.Port, f.Baud, f.Flow)
	}
	return err
}

// 찾고, 찾으면 settings.ini 에 저장
func scanAndSaveLocked(cur PrinterCfg) (*scanFound, []scanPort) {
	f, res := scanLocked(cur)
	if f != nil {
		if err := saveFound(f); err != nil {
			log.Printf("자동 찾기 결과를 저장하지 못했어요: %v", err)
		}
	}
	return f, res
}

// printer_port = auto 이면 켜질 때 한 번 찾아 둠
func printerAutoStart() {
	p := getSettings().Printer
	if p.Mode != "serial" || p.Port != "AUTO" {
		return
	}
	time.Sleep(2 * time.Second)
	printMu.Lock()
	defer printMu.Unlock()
	if p = getSettings().Printer; p.Port == "AUTO" {
		scanAndSaveLocked(p)
	}
}

func handlePrinterScan(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	if !sameOrigin(r, s) || r.Method != http.MethodPost {
		writeJSON(w, 403, map[string]any{"ok": false})
		return
	}
	var in struct {
		Save bool
		Baud int // 먼저 시험할 속도 (화면에서 고른 값)
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in)
	cur := s.Printer
	if in.Baud > 0 {
		cur.Baud = in.Baud
	}
	if !printMu.TryLock() {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "지금 출력 중이에요. 잠시 뒤 다시 눌러 주세요"})
		return
	}
	defer printMu.Unlock()
	start := time.Now()
	var f *scanFound
	var res []scanPort
	if in.Save {
		f, res = scanAndSaveLocked(cur)
	} else {
		f, res = scanLocked(cur)
	}
	if res == nil {
		res = []scanPort{}
	}
	out := map[string]any{"ok": true, "ports": res, "seconds": time.Since(start).Seconds()}
	if f != nil {
		out["found"] = f
		out["saved"] = in.Save
	}
	writeJSON(w, 200, out)
}
