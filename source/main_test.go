package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSpeechAndWAV(t *testing.T) {
	pcm := make([]int16, 16000*8)
	if hasSpeech(pcm, 350) {
		t.Fatal("silence flagged")
	}
	for i := 0; i < 9600; i++ {
		pcm[i] = 1000
	}
	if !hasSpeech(pcm, 350) {
		t.Fatal("speech gate failed")
	}
	p := filepath.Join(t.TempDir(), "x.wav")
	if e := wav(p, pcm); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil || len(b) != 44+len(pcm)*2 || string(b[:4]) != "RIFF" || string(b[36:40]) != "data" {
		t.Fatal("invalid WAV")
	}
}
func TestHTTP(t *testing.T) {
	a := &App{root: t.TempDir(), token: "testtoken", config: defaults()}
	h := a.handler()
	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, baseURL+path, strings.NewReader(body))
		r.Header.Set("X-Stream-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if call("GET", "/", "", "").Code != 200 {
		t.Fatal("dashboard missing")
	}
	if call("GET", "/overlay", "", "").Code != 200 {
		t.Fatal("overlay missing")
	}
	if call("POST", "/api/action", `{"action":"demo"}`, "").Code != 403 {
		t.Fatal("missing auth accepted")
	}
	if call("GET", "/api/state", "", "").Code != 403 {
		t.Fatal("private state exposed")
	}
	if w := call("POST", "/api/action", `{"action":"demo"}`, "testtoken"); !strings.Contains(w.Body.String(), "true") {
		t.Fatal(w.Body.String())
	}
	var n News
	if e := json.Unmarshal(call("GET", "/api/news", "", "").Body.Bytes(), &n); e != nil || n.ID == "" || !n.Demo || n.Expires <= n.Created {
		t.Fatal("demo missing")
	}
	call("POST", "/api/action", `{"action":"clear"}`, "testtoken")
	json.Unmarshal(call("GET", "/api/news", "", "").Body.Bytes(), &n)
	if n.ID != "" {
		t.Fatal("clear failed")
	}
	a.config.Whisper = filepath.Join(a.root,"missing-custom.exe")
 if w := call("POST", "/api/action", `{"action":"start"}`, "testtoken"); !strings.Contains(w.Body.String(), "Пользовательские") {
		t.Fatal("dependency check", w.Body.String())
	}
	c := defaults()
	c.Interval = 1
	c.Volume = 999
	b, _ := json.Marshal(map[string]any{"action": "settings", "config": c})
	call("POST", "/api/action", string(b), "testtoken")
	if a.config.Interval != 20 || a.config.Volume != 100 {
		t.Fatal("config validation")
	}
	if _, e := os.Stat(filepath.Join(a.root, "settings.json")); e != nil {
		t.Fatal(e)
	}
}

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGeneration(t *testing.T) {
	orig := ollamaHTTP
	defer func() { ollamaHTTP = orig }()
	ollamaHTTP = &http.Client{Transport: mockTransport(func(r *http.Request) (*http.Response, error) {
		var p map[string]any
		json.NewDecoder(r.Body).Decode(&p)
		if r.URL.Host != "127.0.0.1:11434" || p["stream"] != false || p["keep_alive"].(float64) != 0 {
			t.Fatal("wrong API request")
		}
		w := httptest.NewRecorder()
		json.NewEncoder(w).Encode(map[string]string{"response": `{"headline":"Крипам объявили выговор","detail":"Редакция в шоке."}`})
		return w.Result(), nil
	})}
	h, d, e := generate(context.Background(), defaults(), "Крипы убежали")
	if e != nil || h != "Крипам объявили выговор" || d == "" {
		t.Fatal(h, d, e)
	}
}

func TestIntroSettingAndMigration(t *testing.T) {
	c := defaults()
	if !c.Intro {
		t.Fatal("default intro must be enabled")
	}
	if err := json.Unmarshal([]byte(`{"theme":"blue","duration":12}`), &c); err != nil || !c.Intro {
		t.Fatal("old settings lost default introduction")
	}
	a := &App{config: c}
	a.demo()
	if !a.current.Intro || a.current.Theme != "blue" {
		t.Fatal("intro or theme not passed to overlay")
	}
	c.Intro = false
	a.config = c
	a.demo()
	if a.current.Intro {
		t.Fatal("intro could not be disabled")
	}
}

func TestUpdateSafety(t *testing.T) {
	if newer("v1.2.0") || newer("v1.1.9") || !newer("v1.2.1") || newer("v1.3.0-beta") {
		t.Fatal("version comparison")
	}
	a := ReleaseAsset{Name: "StreamSvodka.exe", URL: "https://github.com/44hemuz4/Streamhotnews/releases/download/v1.3.0/StreamSvodka.exe"}
	if !safeAsset(a, "v1.3.0") {
		t.Fatal("valid asset rejected")
	}
	a.URL = "https://evil.example/44hemuz4/Streamhotnews/releases/download/v1.3.0/StreamSvodka.exe"
	if safeAsset(a, "v1.3.0") {
		t.Fatal("untrusted asset accepted")
	}
}

func TestNewsWaitAndHistory(t *testing.T) {
	a := &App{config: defaults()}
	result := make(chan News, 1)
	go func() { result <- a.waitNews(context.Background(), "", 4*time.Second) }()
	a.demo()
	select {
	case n := <-result:
		if n.ID == "" {
			t.Fatal("not notified")
		}
	case <-time.After(time.Second):
		t.Fatal("publish not delivered")
	}
	id := a.current.ID
	go func() { result <- a.waitNews(context.Background(), id, 4*time.Second) }()
	a.clear()
	select {
	case n := <-result:
		if n.ID != "" {
			t.Fatal("clear not delivered")
		}
	case <-time.After(time.Second):
		t.Fatal("clear not delivered")
	}
	for i := 0; i < 30; i++ {
		a.demo()
	}
	if len(a.history) != 20 || a.history[0].ID != a.current.ID {
		t.Fatal("history capacity/order")
	}
}
