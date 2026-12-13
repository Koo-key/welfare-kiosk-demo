// 이 컴퓨터 안 음성 인식 (whisper.cpp)
//
// C:\welfare-kiosk\stt 폴더의 whisper-server.exe 를 이 프로그램이 대신 켜 두고,
// 앱이 녹음한 목소리(WAV)를 POST /stt 로 받아 글자로 바꿔 돌려줍니다.
// 목소리는 이 컴퓨터 밖으로 나가지 않고, 파일로 저장하지도 않습니다.
//   - GET  /stt  : {"ready": true/false, "fallback": true/false}  (앱이 처음에 확인)
//   - POST /stt  : 몸통 = 16kHz 모노 WAV  →  {"text": "..."}
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// 위스퍼가 엉뚱하게 지어내기 쉬운 말 (조용할 때 자주 나옴) → 버림
var sttJunk = []string{"시청해주셔서", "시청해 주셔서", "구독과 좋아요", "구독 좋아요", "MBC 뉴스", "KBS 뉴스", "SBS 뉴스",
	"자막 제공", "자막by", "한글자막", "다음 영상에서", "감사합니다.감사합니다", "[음악]", "(음악)", "♪"}

// 위스퍼에게 미리 알려 주는 말 (복지 용어를 더 잘 알아듣게)
const sttPrompt = "주민센터 복지 안내입니다. 기초연금, 기초생활수급, 주거급여, 긴급복지, 장애인, 임신, 출산, 아동수당, 한부모, 일자리, 바우처, 아파트 단지, 동."

type sttState struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{} // 꺼지면 닫힘
	model   string
	threads int
	ready   bool
	msg     string // 상태 안내(사람이 읽는 말)
	busy    sync.Mutex
}

var stt sttState

func sttDir() string { return filepath.Join(baseDir, "stt") }

func sttExe() string { return filepath.Join(sttDir(), "whisper-server.exe") }

func sttModelPath(s Settings) string {
	m := s.STTModel
	if filepath.IsAbs(m) {
		return m
	}
	return filepath.Join(sttDir(), m)
}

func sttAddr(s Settings) string { return fmt.Sprintf("127.0.0.1:%d", s.STTPort) }

func portAnswers(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// 설정을 보고 위스퍼를 켜거나 끔. 몇 초마다 불려서, 꺼지면 다시 켬.
func sttSupervise() {
	fails := 0
	for {
		s := getSettings()
		wait := sttTick(s, &fails)
		time.Sleep(wait)
	}
}

func sttTick(s Settings, fails *int) time.Duration {
	stt.mu.Lock()
	defer stt.mu.Unlock()
	exe := sttExe()
	if runtime.GOOS != "windows" { // 윈도우가 아닌 곳(시험용)
		exe = strings.TrimSuffix(exe, ".exe")
	}
	model := sttModelPath(s)

	want := s.STTOn
	if want {
		if _, err := os.Stat(exe); err != nil {
			want, stt.msg = false, "음성 인식 프로그램이 없어요 (stt\\whisper-server.exe)"
		} else if _, err := os.Stat(model); err != nil {
			want, stt.msg = false, "음성 인식 모델 파일이 없어요 ("+filepath.Base(model)+"). '음성인식 설치'를 실행해 주세요"
		}
	} else {
		stt.msg = "쓰지 않음 (settings.ini 의 stt = " + s.STTEngine + ")"
	}

	running := stt.cmd != nil && !closed(stt.done)
	// 모델·스레드를 바꿨으면 다시 켬
	if running && (!want || stt.model != model || stt.threads != s.STTThreads) {
		log.Printf("음성 인식 다시 시작 (설정 바뀜)")
		_ = stt.cmd.Process.Kill()
		running = false
		stt.cmd = nil
	}
	if !want {
		stt.ready = false
		return 5 * time.Second
	}
	if running {
		stt.ready = portAnswers(sttAddr(s))
		if stt.ready {
			stt.msg = "켜져 있음"
			*fails = 0
		}
		return 3 * time.Second
	}
	if portAnswers(sttAddr(s)) {
		// 예전에 켜 둔 것이 남아 있으면 그대로 씀
		stt.ready, stt.msg = true, "켜져 있음"
		return 5 * time.Second
	}
	if *fails >= 5 {
		stt.ready = false
		stt.msg = "음성 인식이 계속 꺼져요. relay.log 를 확인해 주세요 (컴퓨터를 다시 켜면 다시 시도해요)"
		return time.Minute
	}
	args := []string{"-m", model, "--host", "127.0.0.1", "--port", fmt.Sprint(s.STTPort),
		"-l", "ko", "-t", fmt.Sprint(s.STTThreads), "-nt", "-sns"}
	cmd := exec.Command(exe, args...)
	cmd.Dir = sttDir()
	hideWindow(cmd)
	lf, _ := os.OpenFile(filepath.Join(baseDir, "stt.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if lf != nil {
		cmd.Stdout, cmd.Stderr = lf, lf
	}
	if err := cmd.Start(); err != nil {
		*fails++
		stt.ready, stt.msg = false, "음성 인식 프로그램을 켜지 못했어요: "+err.Error()
		log.Printf("%s", stt.msg)
		return 10 * time.Second
	}
	killWithParent(cmd)
	done := make(chan struct{})
	stt.cmd, stt.done, stt.model, stt.threads, stt.ready, stt.msg = cmd, done, model, s.STTThreads, false, "켜는 중 (모델 읽는 중)"
	*fails++
	log.Printf("음성 인식 켜는 중: 모델 %s, 스레드 %d", filepath.Base(model), s.STTThreads)
	go func(c *exec.Cmd, f *os.File) {
		err := c.Wait()
		close(done)
		if f != nil {
			f.Close()
		}
		log.Printf("음성 인식 프로그램이 꺼졌어요: %v", err)
	}(cmd, lf)
	return 2 * time.Second
}

func closed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func sttStop() {
	stt.mu.Lock()
	defer stt.mu.Unlock()
	if stt.cmd != nil && !closed(stt.done) {
		_ = stt.cmd.Process.Kill()
	}
}

func sttStatus() (bool, string) {
	stt.mu.Lock()
	defer stt.mu.Unlock()
	return stt.ready, stt.msg
}

func cleanSTT(t string) string {
	t = strings.TrimSpace(strings.ReplaceAll(t, "\n", " "))
	for _, j := range sttJunk {
		if strings.Contains(t, j) {
			return ""
		}
	}
	// 미리 알려 준 말을 그대로 따라 한 경우
	if strings.Contains(t, "주민센터 복지 안내입니다") || strings.Contains(t, "기초연금, 기초생활수급, 주거급여") {
		return ""
	}
	return t
}

func handleSTT(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	if !cors(w, r, s) {
		writeJSON(w, 403, map[string]any{"error": "허용되지 않은 주소에서 온 요청이에요"})
		return
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	ready, msg := sttStatus()
	if s.STTEngine == "clova" {
		ready, msg = s.ClovaKey != "", "네이버 클로바 음성 인식"
		if !ready {
			msg = "settings.ini 에 clova_secret 이 없어요"
		}
	}
	if r.Method == http.MethodGet {
		// 화면에서 마이크를 못 켰을 때 이유만 남김 (예: NotFoundError = 마이크 없음, NotReadableError = 다른 프로그램이 사용 중)
		if e := r.URL.Query().Get("mic_error"); e != "" {
			e = regexp.MustCompile(`[^A-Za-z_]`).ReplaceAllString(e, "")
			if len(e) > 40 {
				e = e[:40]
			}
			log.Printf("화면에서 마이크를 켜지 못함: %s", e)
		}
		writeJSON(w, 200, map[string]any{"engine": s.STTEngine, "ready": ready, "fallback": s.STTFallback && s.STTEngine == "local", "message": msg})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "POST 로 보내 주세요"})
		return
	}
	if !ready {
		writeJSON(w, 503, map[string]any{"error": "stt_not_ready", "message": msg})
		return
	}
	audio, err := io.ReadAll(io.LimitReader(r.Body, 3<<20))
	if err != nil || len(audio) < 1000 || !bytes.HasPrefix(audio, []byte("RIFF")) {
		writeJSON(w, 400, map[string]any{"error": "WAV 녹음이 아니에요"})
		return
	}
	if s.STTEngine == "clova" {
		clovaSTT(w, s, audio)
		return
	}
	// 한 번에 하나씩 (작은 컴퓨터라 동시에 돌리면 둘 다 느려짐)
	stt.busy.Lock()
	defer stt.busy.Unlock()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "a.wav")
	_, _ = fw.Write(audio)
	_ = mw.WriteField("response_format", "json")
	_ = mw.WriteField("language", "ko")
	_ = mw.WriteField("temperature", "0")
	// 한글을 실행 인자로 넘기면 윈도우에서 글자가 깨져서, 요청마다 함께 보냄
	_ = mw.WriteField("prompt", sttPrompt)
	_ = mw.Close()
	audio = nil

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(s.STTTimeout)*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://"+sttAddr(s)+"/inference", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	start := time.Now()
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		why := "음성 인식 응답 없음"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			why = fmt.Sprintf("음성 인식이 %d초 안에 끝나지 않음 (stt_model 을 더 작은 것으로 바꿔 보세요)", s.STTTimeout)
		}
		log.Printf("%s", why)
		writeJSON(w, 504, map[string]any{"error": "stt_failed"})
		return
	}
	defer resp.Body.Close()
	var out struct {
		Text  string `json:"text"`
		Error string `json:"error"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := json.Unmarshal(b, &out); err != nil || resp.StatusCode != 200 || out.Error != "" {
		log.Printf("음성 인식 실패 (응답 %d)", resp.StatusCode)
		writeJSON(w, 502, map[string]any{"error": "stt_failed"})
		return
	}
	text := cleanSTT(out.Text)
	// 주민이 한 말은 남기지 않음. 시간과 글자 수만.
	log.Printf("음성 인식 (%.1f초, %d글자)", time.Since(start).Seconds(), len([]rune(text)))
	writeJSON(w, 200, map[string]any{"text": text})
}

// 네이버 클로바 음성 인식 (stt = clova). 녹음(WAV)을 클로바로 보내 글자로 받음.
//
//	CLOVA Speech 단문 인식: clova_secret 만 넣으면 됨 (X-CLOVASPEECH-API-KEY)
//	CLOVA Speech Recognition(CSR, 예전 상품): clova_key_id + clova_secret 둘 다 넣으면 그쪽으로 보냄
//
// 목소리와 글자는 파일로 남기지 않음. 하루 한도(stt_daily_limit)를 넘으면 보내지 않음.
func clovaSTT(w http.ResponseWriter, s Settings, audio []byte) {
	if why := sttUse.take(s.STTDailyLimit, s.PerMinuteLimit); why != "" {
		log.Printf("음성 인식 한도 도달(%s) - 클로바로 보내지 않음", why)
		writeJSON(w, 429, map[string]any{"error": why})
		return
	}
	url := s.ClovaURL
	h := map[string]string{"Content-Type": "application/octet-stream"}
	if s.ClovaKeyID != "" {
		if url == "" {
			url = "https://naveropenapi.apigw.ntruss.com/recog/v1/stt?lang=Kor"
		}
		h["X-NCP-APIGW-API-KEY-ID"] = s.ClovaKeyID
		h["X-NCP-APIGW-API-KEY"] = s.ClovaKey
	} else {
		if url == "" {
			url = "https://clovaspeech-gw.ncloud.com/recog/v1/stt?lang=Kor"
		}
		h["X-CLOVASPEECH-API-KEY"] = s.ClovaKey
	}
	// 콘솔에서 복사한 주소에 언어가 없으면 한국어를 붙임
	if !strings.Contains(url, "lang=") {
		if strings.Contains(url, "?") {
			url += "&lang=Kor"
		} else {
			url += "?lang=Kor"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(s.STTTimeout)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(audio))
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "stt_failed"})
		return
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("클로바 음성 인식 응답 없음 (%.1f초)", time.Since(start).Seconds())
		writeJSON(w, 504, map[string]any{"error": "stt_failed"})
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Text string `json:"text"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil {
		hint := ""
		switch resp.StatusCode {
		case 401, 403:
			hint = " (clova_secret 키를 확인하세요)"
		case 429:
			hint = " (클로바 쪽 사용 한도)"
		}
		// 응답 내용에는 주민이 한 말이 들어 있을 수 있어 남기지 않음. 번호만.
		log.Printf("클로바 음성 인식 실패 (응답 %d)%s", resp.StatusCode, hint)
		writeJSON(w, 502, map[string]any{"error": "stt_failed"})
		return
	}
	text := cleanSTT(out.Text)
	log.Printf("클로바 음성 인식 (%.1f초, %d글자)", time.Since(start).Seconds(), len([]rune(text)))
	writeJSON(w, 200, map[string]any{"text": text})
}
