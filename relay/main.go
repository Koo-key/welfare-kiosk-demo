// 주민센터 AI 복지안내 - AI 중계 프로그램 (welfare-ai-relay)
//
// 미니PC 안에서만 돌며, API 키를 웹페이지 대신 이 프로그램의 settings.ini 에 둡니다.
//   - 127.0.0.1(이 컴퓨터)에서 오는 요청만 받습니다.
//   - GET  /        : web 폴더의 키오스크 앱(index.html)을 보여 줍니다.
//   - POST /ai      : 앱이 보내는 {"prompt": "..."} 를 AI 회사에 전달하고 {"index":[...]} 로 돌려줍니다.
//   - GET  /status  : 오늘 사용 횟수, 한도, 모델 등 상태 확인(키는 보이지 않음).
//   - GET/POST /stt : 이 컴퓨터 안 음성 인식(위스퍼). stt.go 참고.
//
// AI 회사를 바꾸려면 settings.ini 의 provider / model / api_key 만 고치면 됩니다.
// 새 회사를 추가하려면 아래 callProvider 에 경우 하나를 더하면 됩니다.
package main

import (
	"bufio"
	"bytes"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed settings.example.ini
var exampleSettings []byte

const version = "1.1.0"

var baseDir string

// ---------------------------------------------------------------- 설정

type Settings struct {
	Provider        string
	APIKey          string
	Model           string
	DailyLimit      int
	PerMinuteLimit  int
	Timeout         time.Duration
	ReasoningEffort string
	APIURL          string
	Port            int
	AllowedOrigins  []string
	AdminPin        string // 직원 설정 비밀번호를 잊었을 때 쓰는 비상 비밀번호 (비우면 안 씀)
	// 이 컴퓨터 안 음성 인식 (stt.go)
	STTEngine   string // browser | local | off
	STTOn       bool
	STTModel    string
	STTThreads  int
	STTTimeout  int
	STTPort     int
	STTFallback bool
}

var (
	setMu    sync.Mutex
	settings Settings
	setMtime time.Time
	setErr   string
)

func settingsPath() string { return filepath.Join(baseDir, "settings.ini") }

func parseSettings(b []byte) Settings {
	s := Settings{Provider: "gemini", Model: "gemini-3.1-flash-lite", DailyLimit: 300, PerMinuteLimit: 20,
		Timeout: 10 * time.Second, Port: 8787, ReasoningEffort: "",
		STTEngine: "browser", STTOn: false, STTModel: "ggml-small-q8_0.bin", STTThreads: 4, STTTimeout: 20, STTPort: 8788}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}) // 메모장 BOM
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		num := func(def int) int {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return def
			}
			return n
		}
		switch k {
		case "provider":
			s.Provider = strings.ToLower(v)
		case "api_key":
			s.APIKey = v
		case "model":
			s.Model = v
		case "daily_limit":
			s.DailyLimit = num(s.DailyLimit)
		case "per_minute_limit":
			s.PerMinuteLimit = num(s.PerMinuteLimit)
		case "timeout_seconds":
			if n := num(10); n > 0 {
				s.Timeout = time.Duration(n) * time.Second
			}
		case "reasoning_effort":
			s.ReasoningEffort = v
		case "api_url":
			s.APIURL = v
		case "port":
			if n := num(8787); n > 0 && n < 65536 {
				s.Port = n
			}
		case "stt":
			// browser = 크롬(구글) 음성 인식, local = 이 컴퓨터 안 위스퍼, off = 음성 입력 끔
			switch strings.ToLower(v) {
			case "local", "whisper", "위스퍼", "on":
				s.STTEngine, s.STTOn = "local", true
			case "off", "no", "끔":
				s.STTEngine, s.STTOn = "off", false
			default: // browser, chrome, google ...
				s.STTEngine, s.STTOn = "browser", false
			}
		case "admin_pin":
			s.AdminPin = v
		case "stt_model":
			if v != "" {
				s.STTModel = v
			}
		case "stt_threads":
			if n := num(4); n > 0 && n <= 64 {
				s.STTThreads = n
			}
		case "stt_timeout_seconds":
			if n := num(20); n > 0 {
				s.STTTimeout = n
			}
		case "stt_port":
			if n := num(8788); n > 0 && n < 65536 {
				s.STTPort = n
			}
		case "browser_stt_fallback":
			s.STTFallback = !isNo(v)
		case "allowed_origins":
			s.AllowedOrigins = nil
			for _, o := range strings.Split(v, ",") {
				if o = strings.TrimSpace(o); o != "" {
					s.AllowedOrigins = append(s.AllowedOrigins, strings.TrimRight(o, "/"))
				}
			}
		}
	}
	return s
}

// off, no, false, 0, 끔, 아니오 → 끔
func isNo(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "no", "false", "0", "n", "끔", "아니오", "아니요":
		return true
	}
	return false
}

// 파일이 바뀌었으면 다시 읽음 → 메모장에서 저장하면 바로 적용
func getSettings() Settings {
	setMu.Lock()
	defer setMu.Unlock()
	st, err := os.Stat(settingsPath())
	if err != nil {
		setErr = "settings.ini 파일을 찾을 수 없어요"
		return settings
	}
	if !st.ModTime().Equal(setMtime) {
		b, err := os.ReadFile(settingsPath())
		if err == nil {
			settings = parseSettings(b)
			setMtime = st.ModTime()
			setErr = ""
			log.Printf("설정 읽음: provider=%s model=%s 하루한도=%d", settings.Provider, settings.Model, settings.DailyLimit)
		}
	}
	return settings
}

// ---------------------------------------------------------------- 사용 횟수 (하루 한도)

type usage struct {
	mu     sync.Mutex
	day    string
	count  int
	minute []time.Time
}

var use usage

func usagePath() string { return filepath.Join(baseDir, "usage.txt") }

func (u *usage) load() {
	b, err := os.ReadFile(usagePath())
	if err != nil {
		return
	}
	f := strings.Fields(string(b))
	if len(f) >= 2 {
		u.day = f[0]
		u.count, _ = strconv.Atoi(f[1])
	}
}

func today() string { return time.Now().Format("2006-01-02") }

// 호출 가능하면 횟수를 하나 올리고 "" 반환, 아니면 이유 반환
func (u *usage) take(s Settings) string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if d := today(); u.day != d {
		u.day, u.count = d, 0
	}
	if u.count >= s.DailyLimit {
		return "daily_limit"
	}
	now := time.Now()
	keep := u.minute[:0]
	for _, t := range u.minute {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	u.minute = keep
	if s.PerMinuteLimit > 0 && len(u.minute) >= s.PerMinuteLimit {
		return "per_minute_limit"
	}
	u.minute = append(u.minute, now)
	u.count++
	_ = os.WriteFile(usagePath(), []byte(fmt.Sprintf("%s %d\n", u.day, u.count)), 0o600)
	return ""
}

func (u *usage) snapshot() (string, int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if d := today(); u.day != d {
		return d, 0
	}
	return u.day, u.count
}

// ---------------------------------------------------------------- 개인정보 한 번 더 지우기
// 앱(scrub)에서 이미 지우지만, 혹시 남은 번호·이메일을 AI로 보내기 전에 한 번 더 지움.

var scrubRules = []struct {
	re  *regexp.Regexp
	rep string
}{
	{regexp.MustCompile(`\d{6}\s*-?\s*[1-8]\d{6}`), "(주민번호 지움)"},
	{regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.]+`), "(이메일 지움)"},
	{regexp.MustCompile(`0\d{1,2}[\s.-]?\d{3,4}[\s.-]?\d{4}`), "(전화번호 지움)"},
	{regexp.MustCompile(`\d[\d\s-]{6,}\d`), "(번호 지움)"},
}

func scrub(t string) string {
	for _, r := range scrubRules {
		t = r.re.ReplaceAllString(t, r.rep)
	}
	return t
}

// ---------------------------------------------------------------- AI 회사별 호출

var client = &http.Client{}

const systemMsg = "너는 주민센터 복지 안내 키오스크의 도우미야. 요청한 JSON 한 개만 출력하고 다른 말은 쓰지 마."

func postJSON(url string, headers map[string]string, body any, timeout time.Duration) ([]byte, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c := *client
	c.Timeout = timeout
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode/100 != 2 {
		msg := string(out)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		hint := ""
		switch resp.StatusCode {
		case 401, 403:
			hint = " (API 키를 확인하세요)"
		case 402:
			hint = " (선불 잔액이 없어요. 충전하세요)"
		case 404:
			hint = " (모델 이름을 확인하세요)"
		case 429:
			hint = " (AI 회사 쪽 사용 한도에 걸렸어요)"
		}
		return nil, fmt.Errorf("AI 회사 응답 %d%s: %s", resp.StatusCode, hint, msg)
	}
	return out, nil
}

// 결과는 AI가 쓴 글(text). passthrough 는 받은 JSON 자체를 글로 돌려줌.
func callProvider(s Settings, prompt string) (string, error) {
	switch s.Provider {
	case "openai", "gemini", "compatible":
		url := s.APIURL
		if url == "" {
			switch s.Provider {
			case "openai":
				url = "https://api.openai.com/v1/chat/completions"
			case "gemini":
				url = "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions"
			default:
				return "", errors.New("compatible 은 settings.ini 에 api_url 을 적어야 해요")
			}
		}
		body := map[string]any{
			"model": s.Model,
			"messages": []map[string]string{
				{"role": "system", "content": systemMsg},
				{"role": "user", "content": prompt},
			},
		}
		if s.ReasoningEffort != "" && (s.Provider == "openai" || s.Provider == "gemini") {
			body["reasoning_effort"] = s.ReasoningEffort
		}
		out, err := postJSON(url, map[string]string{"Authorization": "Bearer " + s.APIKey}, body, s.Timeout)
		if err != nil {
			return "", err
		}
		var r struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(out, &r); err != nil || len(r.Choices) == 0 {
			return "", errors.New("AI 답을 읽지 못했어요")
		}
		return r.Choices[0].Message.Content, nil

	case "anthropic", "claude":
		url := s.APIURL
		if url == "" {
			url = "https://api.anthropic.com/v1/messages"
		}
		body := map[string]any{
			"model":      s.Model,
			"max_tokens": 200,
			"system":     systemMsg,
			"messages":   []map[string]string{{"role": "user", "content": prompt}},
		}
		out, err := postJSON(url, map[string]string{"x-api-key": s.APIKey, "anthropic-version": "2023-06-01"}, body, s.Timeout)
		if err != nil {
			return "", err
		}
		var r struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(out, &r); err != nil {
			return "", errors.New("AI 답을 읽지 못했어요")
		}
		var sb strings.Builder
		for _, c := range r.Content {
			if c.Type == "text" {
				sb.WriteString(c.Text)
			}
		}
		return sb.String(), nil

	case "passthrough":
		if s.APIURL == "" {
			return "", errors.New("passthrough 는 settings.ini 에 api_url 을 적어야 해요")
		}
		h := map[string]string{}
		if s.APIKey != "" {
			h["Authorization"] = "Bearer " + s.APIKey
		}
		out, err := postJSON(s.APIURL, h, map[string]string{"prompt": prompt}, s.Timeout)
		return string(out), err
	}
	return "", fmt.Errorf("모르는 provider: %q (openai, anthropic, gemini, compatible, passthrough 중 하나)", s.Provider)
}

// AI가 쓴 글에서 {"index":[...]} 를 찾아 숫자 목록으로
var objRe = regexp.MustCompile(`(?s)\{.*\}`)

func extractIndex(text string) []int {
	res := []int{}
	m := objRe.FindString(text)
	if m == "" {
		return res
	}
	var v struct {
		Index []any `json:"index"`
	}
	if json.Unmarshal([]byte(m), &v) != nil {
		// 앞뒤에 다른 중괄호가 섞인 경우: "index" 부분만 다시 찾기
		if mm := regexp.MustCompile(`"index"\s*:\s*\[[^\]]*\]`).FindString(text); mm != "" {
			_ = json.Unmarshal([]byte("{"+mm+"}"), &v)
		}
	}
	for _, x := range v.Index {
		switch n := x.(type) {
		case float64:
			if n >= 0 && n < 100 {
				res = append(res, int(n))
			}
		case string:
			if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && i >= 0 && i < 100 {
				res = append(res, i)
			}
		}
	}
	return res
}

// ---------------------------------------------------------------- 웹 서버

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// 같은 주소(localhost:포트)에서 연 앱은 그냥 허용, 그 밖은 allowed_origins 에 있을 때만
func cors(w http.ResponseWriter, r *http.Request, s Settings) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	self := []string{fmt.Sprintf("http://localhost:%d", s.Port), fmt.Sprintf("http://127.0.0.1:%d", s.Port)}
	ok := false
	for _, a := range append(self, s.AllowedOrigins...) {
		if strings.EqualFold(o, a) {
			ok = true
		}
	}
	if !ok {
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", o)
	w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.Header().Set("Vary", "Origin")
	return true
}

func handleAI(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	if !cors(w, r, s) {
		writeJSON(w, 403, map[string]any{"index": []int{}, "error": "허용되지 않은 주소에서 온 요청이에요"})
		return
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "POST 로 보내 주세요"})
		return
	}
	var in struct {
		Prompt string `json:"prompt"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil || strings.TrimSpace(in.Prompt) == "" {
		writeJSON(w, 400, map[string]any{"index": []int{}, "error": "prompt 가 비어 있어요"})
		return
	}
	if len([]rune(in.Prompt)) > 4000 {
		writeJSON(w, 400, map[string]any{"index": []int{}, "error": "질문이 너무 길어요"})
		return
	}
	if s.APIKey == "" && s.Provider != "passthrough" {
		writeJSON(w, 503, map[string]any{"index": []int{}, "error": "settings.ini 에 api_key 가 없어요"})
		return
	}
	if why := use.take(s); why != "" {
		log.Printf("한도 도달(%s) - AI 호출 안 함", why)
		writeJSON(w, 429, map[string]any{"index": []int{}, "error": why})
		return
	}
	start := time.Now()
	text, err := callProvider(s, scrub(in.Prompt))
	if err != nil {
		log.Printf("AI 호출 실패 (%.1f초): %v", time.Since(start).Seconds(), err)
		writeJSON(w, 502, map[string]any{"index": []int{}, "error": "AI 연결 실패"})
		return
	}
	idx := extractIndex(text)
	// 대화 내용은 기록하지 않음. 시간·결과 개수만.
	log.Printf("AI 호출 성공 (%.1f초, 고른 개수 %d)", time.Since(start).Seconds(), len(idx))
	writeJSON(w, 200, map[string]any{"index": idx})
}

// 직원 설정 비상 비밀번호 확인: POST /pin {"pin":"..."} → {"ok":true|false}
// 비밀번호 자체는 돌려주지 않음. 틀리면 1초 쉬고, 1분에 5번 넘게 틀리면 잠시 막음.
var pinMu sync.Mutex
var pinFails []time.Time

func handlePin(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	if !cors(w, r, s) {
		writeJSON(w, 403, map[string]any{"ok": false})
		return
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false})
		return
	}
	var in struct {
		Pin string `json:"pin"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	pinMu.Lock()
	now := time.Now()
	keep := pinFails[:0]
	for _, t := range pinFails {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	pinFails = keep
	locked := len(pinFails) >= 5
	pinMu.Unlock()
	if locked {
		writeJSON(w, 429, map[string]any{"ok": false, "error": "여러 번 틀려서 1분 뒤에 다시 해 주세요"})
		return
	}
	want := strings.TrimSpace(s.AdminPin)
	got := strings.TrimSpace(in.Pin)
	if want == "" || got == "" || subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		pinMu.Lock()
		pinFails = append(pinFails, now)
		pinMu.Unlock()
		time.Sleep(time.Second)
		writeJSON(w, 200, map[string]any{"ok": false})
		return
	}
	log.Printf("직원 설정: settings.ini 의 비상 비밀번호로 들어옴")
	writeJSON(w, 200, map[string]any{"ok": true})
}

func handleStatus(w http.ResponseWriter, r *http.Request) {
	s := getSettings()
	day, n := use.snapshot()
	sttOK, sttMsg := sttStatus()
	sttLine := "❌ " + sttMsg
	switch {
	case s.STTEngine == "browser":
		sttLine = "크롬(구글) 음성 인식 사용 중 · 이 컴퓨터 안 음성 인식으로 바꾸려면 settings.ini 에서 stt = local"
	case s.STTEngine == "off":
		sttLine = "꺼 둠 (버튼·글자로만 답해요)"
	case sttOK:
		sttLine = "✅ 켜져 있음 (목소리가 이 컴퓨터 밖으로 나가지 않아요) · 모델 " + s.STTModel
	}
	key := "없음 (settings.ini 에 넣어 주세요)"
	if s.APIKey != "" {
		key = "들어 있음"
	}
	if strings.Contains(r.URL.RawQuery, "json") {
		writeJSON(w, 200, map[string]any{"ok": true, "version": version, "provider": s.Provider, "model": s.Model,
			"day": day, "used": n, "daily_limit": s.DailyLimit, "has_key": s.APIKey != "", "settings_error": setErr,
			"stt_ready": sttOK, "stt_model": s.STTModel, "stt_message": sttMsg})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	e := html.EscapeString
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>AI 중계 프로그램 상태</title>
<style>body{font:20px/1.6 sans-serif;max-width:640px;margin:40px auto;padding:0 16px}td{padding:6px 14px;border-bottom:1px solid #ddd}</style>
<h1>AI 중계 프로그램이 켜져 있어요 ✅</h1><table>
<tr><td>오늘 날짜</td><td>%s</td></tr>
<tr><td>오늘 AI 사용</td><td><b>%d</b> / %d 번</td></tr>
<tr><td>AI 회사</td><td>%s</td></tr>
<tr><td>모델</td><td>%s</td></tr>
<tr><td>API 키</td><td>%s</td></tr>
<tr><td>음성 인식</td><td>%s</td></tr>
<tr><td>설정 파일</td><td>%s</td></tr>
<tr><td>프로그램 버전</td><td>%s</td></tr></table>
<p><a href="/">키오스크 화면 열기</a></p>`, e(day), n, s.DailyLimit, e(s.Provider), e(s.Model), e(key), e(sttLine), e(settingsPath()+" "+setErr), version)
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		exe = "."
	}
	baseDir = filepath.Dir(exe)
	if d := os.Getenv("RELAY_DIR"); d != "" { // 시험용
		baseDir = d
	}

	// 기록 파일 (1MB 넘으면 새로 시작). 대화 내용은 남기지 않음.
	lp := filepath.Join(baseDir, "relay.log")
	if st, err := os.Stat(lp); err == nil && st.Size() > 1<<20 {
		_ = os.Rename(lp, lp+".old")
	}
	if f, err := os.OpenFile(lp, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		log.SetOutput(io.MultiWriter(f, os.Stderr))
	}

	if _, err := os.Stat(settingsPath()); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(settingsPath(), exampleSettings, 0o600)
		log.Printf("settings.ini 가 없어 새로 만들었어요")
	}
	_ = os.MkdirAll(filepath.Join(baseDir, "캐릭터"), 0o755)
	s := getSettings()
	use.load()

	mux := http.NewServeMux()
	mux.HandleFunc("/ai", handleAI)
	mux.HandleFunc("/status", handleStatus)
	mux.HandleFunc("/pin", handlePin)
	mux.HandleFunc("/stt", handleSTT)
	// 캐릭터 그림: C:\welfare-kiosk\캐릭터 폴더의 PNG 를 /캐릭터/... 로 (앱이 상대 주소로 불러 봄)
	chars := http.StripPrefix("/캐릭터/", http.FileServer(http.Dir(filepath.Join(baseDir, "캐릭터"))))
	mux.HandleFunc("/캐릭터/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		chars.ServeHTTP(w, r)
	})
	web := http.FileServer(http.Dir(filepath.Join(baseDir, "web")))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		web.ServeHTTP(w, r)
	})

	// 이 컴퓨터 안(127.0.0.1)에서만 받음. 바깥 와이파이에서는 접속 불가.
	addr := fmt.Sprintf("127.0.0.1:%d", s.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("이미 켜져 있거나 %d 번을 다른 프로그램이 쓰고 있어요: %v", s.Port, err)
		os.Exit(1)
	}
	log.Printf("AI 중계 프로그램 %s 시작: http://localhost:%d", version, s.Port)
	// 주소 이름이 localhost / 127.0.0.1 인 요청만 (DNS 리바인딩 방지)
	guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			h = r.Host
		}
		if h != "localhost" && h != "127.0.0.1" {
			http.Error(w, "forbidden", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: guard, ReadHeaderTimeout: 10 * time.Second}
	go sttSupervise()
	err = srv.Serve(ln)
	sttStop()
	log.Fatal(err)
}
