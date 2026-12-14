// 영수증 프린터 직접 출력 (윈도우 드라이버 없이 시리얼 포트로)
//
// 키오스크 화면이 안내지를 흑백 그림(1비트)으로 만들어 POST /print 로 보내면,
// 이 프로그램이 ESC/POS 명령(초기화 → 래스터 그림 → 종이 밀기 → 자르기)으로 바꿔
// settings.ini 의 printer_port(예: COM5)로 바로 보냅니다. 한글은 프린터 글꼴에 기대지 않고 그림으로 찍습니다.
//
//   - GET  /print          : {"mode":"serial"|"browser","width":576,"scale":1} 화면이 그림 폭을 정할 때
//   - POST /print          : {"w":576,"h":900,"scale":1,"bits":"base64"} → {"ok":true,"sent":12345}
//     실패해도 "sent":0 이면 화면은 기존 인쇄 창(window.print)으로 되돌아갑니다.
//   - GET  /printer        : 직원용 프린터 시험 화면 (설정 몇 개 바꿔 시험 한 장, 저장)
//   - POST /printer/save   : 시험 화면에서 고른 값을 settings.ini 에 저장
//   - GET  /printer/ports  : COM 포트 목록과 고른 포트의 신호(CTS/DSR) 상태
//   - POST /printer/scan   : 프린터 자동 찾기 (printer_scan.go)
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/encoding/korean"
)

type PrinterCfg struct {
	Mode     string // serial | browser
	Port     string // COM5
	Baud     int    // 19200
	Flow     string // rtscts | none | xonxoff | dsrdtr
	Quality  string // auto | fine | fast
	Image    string // gsv0 | escstar | text(프린터 한글 글꼴로 글자만, 약도 없음)
	Fallback bool   // 직접 출력이 실패하면 윈도우 인쇄 창으로 넘길지 (기본 아니오: 드라이버 무한 출력 방지)
	Cut      string // full | partial | none
	FeedMM   int    // 자르기 전에 밀어 올릴 길이(mm)
	Dots     int    // 한 줄 점 수 (80mm 용지 = 576)
}

func defaultPrinter() PrinterCfg {
	return PrinterCfg{Mode: "serial", Port: "COM5", Baud: 19200, Flow: "rtscts", Quality: "auto", Image: "gsv0", Cut: "full", FeedMM: 20, Dots: 576}
}

var (
	pModes  = []string{"serial", "browser"}
	pFlows  = []string{"rtscts", "none", "xonxoff", "dsrdtr"}
	pQuals  = []string{"auto", "fine", "fast"}
	pImages = []string{"gsv0", "escstar", "text"}
	pCuts   = []string{"full", "partial", "none"}
	pBauds  = []int{9600, 19200, 38400, 57600, 115200}
	rePort  = regexp.MustCompile(`^(?i)COM[0-9]{1,3}$|^/dev/[A-Za-z0-9._/-]+$`)
)

func oneOf(v string, list []string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

func parsePrinterKey(p *PrinterCfg, k, v string) {
	lv := strings.ToLower(strings.TrimSpace(v))
	switch k {
	case "printer":
		switch lv {
		case "serial", "시리얼", "com", "direct", "직접":
			p.Mode = "serial"
		case "browser", "chrome", "크롬", "driver", "드라이버", "window", "windows":
			p.Mode = "browser"
		}
	case "printer_port":
		if lv == "auto" || lv == "자동" {
			p.Port = "AUTO"
		} else if rePort.MatchString(strings.TrimSpace(v)) {
			p.Port = strings.ToUpper(strings.TrimSpace(v))
			if strings.HasPrefix(v, "/dev/") {
				p.Port = strings.TrimSpace(v)
			}
		}
	case "printer_baud":
		if n, err := strconv.Atoi(lv); err == nil && n >= 1200 && n <= 921600 {
			p.Baud = n
		}
	case "printer_flow":
		switch lv {
		case "rtscts", "rts/cts", "rts", "hardware", "하드웨어":
			p.Flow = "rtscts"
		case "none", "no", "off", "없음":
			p.Flow = "none"
		case "xonxoff", "xon/xoff", "xon", "software":
			p.Flow = "xonxoff"
		case "dsrdtr", "dsr/dtr", "dtr", "dsr":
			p.Flow = "dsrdtr"
		}
	case "printer_quality":
		if oneOf(lv, pQuals) {
			p.Quality = lv
		}
	case "printer_image":
		if oneOf(lv, pImages) {
			p.Image = lv
		}
	case "printer_cut":
		if oneOf(lv, pCuts) {
			p.Cut = lv
		}
	case "printer_fallback":
		p.Fallback = !isNo(v) && lv != ""
	case "printer_feed_mm":
		if n, err := strconv.Atoi(lv); err == nil && n >= 0 && n <= 80 {
			p.FeedMM = n
		}
	case "printer_dots":
		if n, err := strconv.Atoi(lv); err == nil && n >= 128 && n <= 1024 && n%8 == 0 {
			p.Dots = n
		}
	}
}

// 화면이 그릴 그림의 폭과 배율. fast = 점 2×2 를 한 점처럼(보낼 양 1/4, 글씨는 조금 거칠어짐)
func (p PrinterCfg) scale() int {
	switch p.Quality {
	case "fine":
		return 1
	case "fast":
		return 2
	}
	if p.Baud >= 57600 {
		return 1
	}
	return 2
}

// ---------------------------------------------------------------- ESC/POS 만들기

type raster struct {
	w, h  int // 점 단위 (w 는 8의 배수)
	scale int
	bits  []byte // 한 줄 w/8 바이트, 왼쪽 점이 높은 비트, 1 = 검정
}

func (r raster) rowBlank(y int) bool {
	rb := r.w / 8
	for _, b := range r.bits[y*rb : (y+1)*rb] {
		if b != 0 {
			return false
		}
	}
	return true
}

// 빈 줄은 그림 대신 종이만 밀어(ESC J) 보낼 양을 줄임
func feedDots(buf *bytes.Buffer, n int) {
	for n > 0 {
		k := n
		if k > 255 {
			k = 255
		}
		buf.Write([]byte{0x1B, 0x4A, byte(k)})
		n -= k
	}
}

// 글자를 프린터 한글(2바이트, 완성형 EUC-KR) 코드로. 못 바꾸는 글자는 ?
func euckr(t string) []byte {
	var out []byte
	enc := korean.EUCKR.NewEncoder()
	for _, c := range t {
		switch {
		case c == '\n':
			out = append(out, '\n')
		case c < 0x20 || c == 0x7F:
		case c < 0x80:
			out = append(out, byte(c))
		default:
			b, err := enc.Bytes([]byte(string(c)))
			if err != nil || len(b) != 2 {
				b = []byte{'?'}
			}
			out = append(out, b...)
		}
	}
	return out
}

func buildJob(p PrinterCfg, r raster, text string) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x1B, 0x40}) // ESC @ 초기화
	if text != "" {
		buf.Write(euckr(text))
		buf.WriteString("\n")
	}
	switch {
	case p.Image == "text" || r.h == 0:
	case p.Image == "escstar":
		writeEscStar(&buf, r)
	default:
		writeGSv0(&buf, r)
	}
	feedDots(&buf, p.FeedMM*8)
	switch p.Cut {
	case "full":
		buf.Write([]byte{0x1D, 0x56, 0x00})
	case "partial":
		buf.Write([]byte{0x1D, 0x56, 0x01})
	}
	return buf.Bytes()
}

// GS v 0 래스터 그림. 96줄씩 끊어 보냄. scale 2 면 m=3(가로·세로 두 배)
func writeGSv0(buf *bytes.Buffer, r raster) {
	rb := r.w / 8
	m := byte(0)
	if r.scale == 2 {
		m = 3
	}
	y := 0
	for y < r.h {
		if r.rowBlank(y) {
			n := 0
			for y < r.h && r.rowBlank(y) {
				y++
				n++
			}
			feedDots(buf, n*r.scale)
			continue
		}
		start := y
		for y < r.h && y-start < 96 && !(y > start && r.rowBlank(y)) {
			y++
		}
		hh := y - start
		buf.Write([]byte{0x1D, 0x76, 0x30, m, byte(rb), byte(rb >> 8), byte(hh), byte(hh >> 8)})
		buf.Write(r.bits[start*rb : y*rb])
	}
}

// ESC * 33 (24점 세로 띠) 방식. GS v 0 를 못 알아듣는 프린터용. 배율은 쓰지 않고 그림을 늘려 보냄
func writeEscStar(buf *bytes.Buffer, r raster) {
	if r.scale == 2 {
		r = upscale2(r)
	}
	buf.Write([]byte{0x1B, 0x33, 24}) // 줄 간격 24점
	at := func(x, y int) bool {
		if y >= r.h {
			return false
		}
		return r.bits[y*(r.w/8)+x/8]&(0x80>>(x%8)) != 0
	}
	for y := 0; y < r.h; y += 24 {
		blank := true
		for yy := y; yy < y+24 && yy < r.h; yy++ {
			if !r.rowBlank(yy) {
				blank = false
				break
			}
		}
		if blank {
			feedDots(buf, 24)
			continue
		}
		buf.Write([]byte{0x1B, 0x2A, 33, byte(r.w), byte(r.w >> 8)})
		for x := 0; x < r.w; x++ {
			for k := 0; k < 3; k++ {
				var b byte
				for bit := 0; bit < 8; bit++ {
					if at(x, y+k*8+bit) {
						b |= 0x80 >> bit
					}
				}
				buf.WriteByte(b)
			}
		}
		buf.WriteByte('\n')
	}
	buf.Write([]byte{0x1B, 0x32}) // 기본 줄 간격
}

func upscale2(r raster) raster {
	o := raster{w: r.w * 2, h: r.h * 2, scale: 1}
	orb, rb := o.w/8, r.w/8
	o.bits = make([]byte, orb*o.h)
	for y := 0; y < r.h; y++ {
		for x := 0; x < r.w; x++ {
			if r.bits[y*rb+x/8]&(0x80>>(x%8)) == 0 {
				continue
			}
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					X, Y := x*2+dx, y*2+dy
					o.bits[Y*orb+X/8] |= 0x80 >> (X % 8)
				}
			}
		}
	}
	return o
}

// ---------------------------------------------------------------- 보내기

var printMu sync.Mutex
var (
	lastMu  sync.Mutex
	lastJob [32]byte
	lastAt  time.Time
)

type portInfo struct {
	Opened bool   `json:"opened"`
	CTS    bool   `json:"cts"`
	DSR    bool   `json:"dsr"`
	Error  string `json:"error,omitempty"`
}

var errNotReady = errors.New("not ready")

// 실제 보내기 (sendSerial 은 printer_windows.go / printer_other.go)
func sendJob(p PrinterCfg, job []byte) (int, error) {
	printMu.Lock()
	defer printMu.Unlock()
	if p.Port == "AUTO" {
		// printer_port = auto 인데 아직 못 찾았으면 여기서 한 번 찾아 봄
		f, _ := scanLocked(p)
		if f == nil {
			return 0, errors.New("프린터를 자동으로 찾지 못했어요. 바탕화면 '프린터 시험'에서 '자동 찾기'를 눌러 주세요")
		}
		p.Port, p.Baud, p.Flow = f.Port, f.Baud, f.Flow
	}
	return sendSerial(p, job)
}

func friendlyErr(p PrinterCfg, err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errNotReady) {
		return fmt.Sprintf("프린터가 받을 준비가 안 됐어요(%s 신호 꺼짐). 용지·덮개·전원을 확인하고, 그래도 안 되면 흐름 제어(printer_flow)를 none 으로 바꿔 시험해 보세요.", map[string]string{"rtscts": "CTS", "dsrdtr": "DSR"}[p.Flow])
	}
	return err.Error()
}

// ---------------------------------------------------------------- HTTP

func sameOrigin(r *http.Request, s Settings) bool {
	o := r.Header.Get("Origin")
	return o == "" || strings.EqualFold(o, fmt.Sprintf("http://localhost:%d", s.Port)) || strings.EqualFold(o, fmt.Sprintf("http://127.0.0.1:%d", s.Port))
}

func handlePrint(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	p := s.Printer
	if !sameOrigin(r, s) {
		writeJSON(w, 403, map[string]any{"ok": false, "sent": 0, "error": "키오스크 화면에서만 출력할 수 있어요"})
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{"fallback": p.Fallback, "image": p.Image, "mode": p.Mode, "width": p.Dots / p.scale(), "scale": p.scale(), "port": p.Port, "baud": p.Baud, "flow": p.Flow})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "sent": 0})
		return
	}
	var in struct {
		W, H, Scale int
		Bits        string
		Text        string // 시험용 글자 한 줄
		Plain       string // 안내지 글자 (printer_image = text 일 때만 씀)
		TextOnly    bool   // 시험 1단계: 글자만
		// 시험 화면에서만: settings.ini 대신 이 값으로 한 번 출력
		Try *struct {
			Port, Flow, Quality, Image, Cut string
			Baud                            int
		}
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "sent": 0, "error": "그림을 읽지 못했어요"})
		return
	}
	if in.Try != nil {
		t := in.Try
		parsePrinterKey(&p, "printer_port", t.Port)
		parsePrinterKey(&p, "printer_flow", t.Flow)
		parsePrinterKey(&p, "printer_quality", t.Quality)
		parsePrinterKey(&p, "printer_image", t.Image)
		parsePrinterKey(&p, "printer_cut", t.Cut)
		parsePrinterKey(&p, "printer_baud", strconv.Itoa(t.Baud))
		p.Mode = "serial"
	}
	if p.Mode != "serial" {
		writeJSON(w, 200, map[string]any{"ok": false, "sent": 0, "error": "printer = browser 라서 인쇄 창으로 출력해요"})
		return
	}
	bits, err := base64.StdEncoding.DecodeString(in.Bits)
	if in.Scale != 2 {
		in.Scale = 1
	}
	if in.TextOnly || p.Image == "text" {
		in.W, in.H, bits, err = 8, 0, nil, nil
	} else if err != nil || in.W <= 0 || in.W%8 != 0 || in.W*in.Scale > p.Dots || in.H <= 0 || in.H > 6000 || len(bits) != in.W/8*in.H {
		writeJSON(w, 400, map[string]any{"ok": false, "sent": 0, "error": "그림 크기가 맞지 않아요"})
		return
	}
	text := []rune(in.Text)
	if len(text) > 200 {
		text = text[:200]
	}
	t := string(text)
	if p.Image == "text" && !in.TextOnly {
		pl := []rune(in.Plain)
		if len(pl) > 3000 {
			pl = pl[:3000]
		}
		if strings.TrimSpace(string(pl)) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "sent": 0, "error": "안내지 글자가 비어 있어요"})
			return
		}
		t = strings.TrimSpace(t + "\n" + string(pl))
	}
	job := buildJob(p, raster{w: in.W, h: in.H, scale: in.Scale, bits: bits}, t)
	// 같은 내용을 15초 안에 또 보내면 무시 (두 번 누름·재전송으로 여러 장 나오는 것 막기)
	sum := sha256.Sum256(job)
	lastMu.Lock()
	dup := sum == lastJob && time.Since(lastAt) < 15*time.Second
	lastMu.Unlock()
	if dup {
		log.Printf("같은 안내지를 15초 안에 또 보내려 해서 건너뜀")
		writeJSON(w, 200, map[string]any{"ok": true, "sent": 0, "skipped": true})
		return
	}
	start := time.Now()
	sent, err := sendJob(p, job)
	if err != nil {
		msg := friendlyErr(p, err)
		log.Printf("영수증 출력 실패 (%s %d %s, %d/%d 바이트 보냄): %v", p.Port, p.Baud, p.Flow, sent, len(job), err)
		writeJSON(w, 200, map[string]any{"ok": false, "sent": sent, "error": msg})
		return
	}
	lastMu.Lock()
	lastJob, lastAt = sum, time.Now()
	lastMu.Unlock()
	// 안내지 내용은 남기지 않음. 크기·시간만.
	log.Printf("영수증 출력 (%s %dbps %s %s, %d바이트, %.1f초)", p.Port, p.Baud, p.Flow, p.Image, len(job), time.Since(start).Seconds())
	writeJSON(w, 200, map[string]any{"ok": true, "sent": sent, "seconds": time.Since(start).Seconds()})
}

func handlePrinterPorts(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	if !sameOrigin(r, s) {
		writeJSON(w, 403, map[string]any{})
		return
	}
	p := s.Printer
	parsePrinterKey(&p, "printer_port", r.URL.Query().Get("port"))
	parsePrinterKey(&p, "printer_baud", r.URL.Query().Get("baud"))
	parsePrinterKey(&p, "printer_flow", r.URL.Query().Get("flow"))
	var info portInfo
	if p.Port == "AUTO" {
		info.Error = "자동(아직 찾기 전)"
	} else if printMu.TryLock() {
		info = probeSerial(p)
		printMu.Unlock()
	} else {
		info.Error = "지금 출력 중이에요"
	}
	writeJSON(w, 200, map[string]any{"ports": listSerialPorts(), "port": p.Port, "info": info})
}

func handlePrinterSave(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	if !sameOrigin(r, s) || r.Method != http.MethodPost {
		writeJSON(w, 403, map[string]any{"ok": false})
		return
	}
	var in map[string]string
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "값을 읽지 못했어요"})
		return
	}
	if code, err := savePrinterValues(in); err != nil {
		writeJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	n := getSettings().Printer
	log.Printf("프린터 설정 저장: %s %s %d %s %s %s", n.Mode, n.Port, n.Baud, n.Flow, n.Quality, n.Image)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// 프린터 값 몇 개를 settings.ini 에 저장 (맞는 값만, 다른 줄은 그대로)
func savePrinterValues(in map[string]string) (int, error) {
	keys := []string{"printer", "printer_port", "printer_baud", "printer_flow", "printer_quality", "printer_image", "printer_cut"}
	limitMu.Lock()
	defer limitMu.Unlock()
	b, err := readSettingsFile()
	if err != nil {
		return 500, errors.New("settings.ini 를 읽지 못했어요")
	}
	for _, k := range keys {
		v, ok := in[k]
		if !ok {
			continue
		}
		var t PrinterCfg
		parsePrinterKey(&t, k, v)
		if t == (PrinterCfg{}) {
			return 400, errors.New(k + " 값이 이상해요: " + v)
		}
		b = setIniValue(b, k, strings.TrimSpace(v))
	}
	if err := writeSettingsFile(b); err != nil {
		return 500, errors.New("settings.ini 에 저장하지 못했어요")
	}
	return 200, nil
}

//go:embed printer_test.html
var printerPage string

func handlePrinterPage(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	p := s.Printer
	cfg, _ := json.Marshal(map[string]any{"mode": p.Mode, "port": p.Port, "baud": p.Baud, "flow": p.Flow, "quality": p.Quality,
		"image": p.Image, "cut": p.Cut, "dots": p.Dots, "bauds": pBauds, "version": version})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, strings.Replace(printerPage, "/*CFG*/{}", string(cfg), 1))
}

func readSettingsFile() ([]byte, error) { return os.ReadFile(settingsPath()) }
func writeSettingsFile(b []byte) error  { return os.WriteFile(settingsPath(), b, 0o600) }
