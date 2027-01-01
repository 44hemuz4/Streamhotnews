package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const version = "1.2.0"
const repoURL = "https://github.com/44hemuz4/Streamhotnews"
const releaseAPI = "https://api.github.com/repos/44hemuz4/Streamhotnews/releases/latest"
const assetName = "StreamSvodka.exe"

type ReleaseAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}
type Release struct {
	Tag    string         `json:"tag_name"`
	Body   string         `json:"body"`
	Assets []ReleaseAsset `json:"assets"`
}
type UpdateState struct {
	Version   string `json:"version"`
	Latest    string `json:"latest"`
	Status    string `json:"status"`
	Notes     string `json:"notes"`
	Available bool   `json:"available"`
	Busy      bool   `json:"busy"`
	Error     string `json:"error"`
}

func versionParts(s string) ([3]int, bool) {
	var v [3]int
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) < 2 || len(parts) > 3 {
		return v, false
	}
	for i, p := range parts {
		x, e := strconv.Atoi(p)
		if e != nil || x < 0 || x > 100000 {
			return v, false
		}
		v[i] = x
	}
	return v, true
}
func newer(s string) bool {
	a, ok := versionParts(s)
	b, _ := versionParts(version)
	if !ok {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
func safeAsset(a ReleaseAsset, tag string) bool {
	u, e := url.Parse(a.URL)
	if e != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Path == "/44hemuz4/Streamhotnews/releases/download/"+tag+"/"+a.Name
}

var githubHTTP = &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 4 || r.URL.Scheme != "https" {
		return errors.New("Небезопасный переход при загрузке")
	}
	switch r.URL.Hostname() {
	case "github.com", "api.github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return nil
	}
	return errors.New("Неподдерживаемый адрес загрузки")
}}

func getGit(ctx context.Context, url string) (*http.Response, error) {
	r, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return nil, e
	}
	r.Header.Set("User-Agent", "StreamSvodka/"+version)
	if strings.HasPrefix(url, "https://api.github.com/") {
		r.Header.Set("Accept", "application/vnd.github+json")
	}
	resp, e := githubHTTP.Do(r)
	if e != nil {
		return nil, e
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub: HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
func latestRelease(ctx context.Context) (Release, error) {
	var r Release
	resp, e := getGit(ctx, releaseAPI)
	if e != nil {
		return r, e
	}
	defer resp.Body.Close()
	e = json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&r)
	if _, ok := versionParts(r.Tag); !ok && e == nil {
		e = errors.New("У релиза нет корректной версии")
	}
	return r, e
}
func findAsset(r Release, name string) (ReleaseAsset, bool) {
	for _, a := range r.Assets {
		if a.Name == name && safeAsset(a, r.Tag) {
			return a, true
		}
	}
	return ReleaseAsset{}, false
}
func checksum(ctx context.Context, r Release, a ReleaseAsset) (string, error) {
	d := strings.TrimPrefix(a.Digest, "sha256:")
	if b, e := hex.DecodeString(d); e == nil && len(b) == 32 {
		return strings.ToLower(d), nil
	}
	sum, ok := findAsset(r, assetName+".sha256")
	if !ok {
		return "", errors.New("В релизе отсутствует SHA256")
	}
	p, e := getGit(ctx, sum.URL)
	if e != nil {
		return "", e
	}
	defer p.Body.Close()
	b, e := io.ReadAll(io.LimitReader(p.Body, 1024))
	if e != nil {
		return "", e
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return "", errors.New("Пустая контрольная сумма")
	}
	d = strings.ToLower(f[0])
	if v, e := hex.DecodeString(d); e != nil || len(v) != 32 {
		return "", errors.New("Некорректная контрольная сумма")
	}
	return d, nil
}
func downloadUpdate(ctx context.Context, root string, r Release) (string, string, error) {
	a, ok := findAsset(r, assetName)
	if !ok || a.Size <= 0 || a.Size > 40<<20 {
		return "", "", errors.New("В релизе нет корректного EXE")
	}
	sum, e := checksum(ctx, r, a)
	if e != nil {
		return "", "", e
	}
	f, e := os.CreateTemp(root, "update-*.download")
	if e != nil {
		return "", "", e
	}
	path := f.Name()
	success := false
	defer func() {
		f.Close()
		if !success {
			os.Remove(path)
		}
	}()
	resp, e := getGit(ctx, a.URL)
	if e != nil {
		return "", "", e
	}
	defer resp.Body.Close()
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, a.Size+1))
	if e != nil {
		return "", "", e
	}
	if n != a.Size || hex.EncodeToString(hash.Sum(nil)) != sum {
		return "", "", errors.New("Размер или SHA256 не совпадает. Обновление отменено")
	}
	if e = f.Close(); e != nil {
		return "", "", e
	}
	success = true
	return path, sum, nil
}
func (a *App) checkUpdate(install bool) error {
	a.mu.Lock()
	if a.update.Busy {
		a.mu.Unlock()
		return errors.New("Обновление уже выполняется")
	}
	if install && (a.running || a.busy || a.lockJob || a.modelStatus.Busy) {
		a.mu.Unlock()
		return errors.New("Поставьте анализ на паузу перед обновлением")
	}
	a.update.Busy = true
	a.update.Error = ""
	a.update.Status = "Проверяю GitHub…"
	if install {
		a.updating = true
	}
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		finish := func(e error, status string) {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.update.Busy = false
			a.updating = false
			a.update.Status = status
			if e != nil {
				a.update.Error = cut(e.Error(), 400)
			}
		}
		r, e := latestRelease(ctx)
		if e != nil {
			finish(e, "Проверка не удалась")
			return
		}
		_, assetOK := findAsset(r, assetName)
		available := newer(r.Tag) && assetOK
		a.mu.Lock()
		a.update.Latest = r.Tag
		a.update.Notes = cut(r.Body, 3500)
		a.update.Available = available
		a.mu.Unlock()
		if !available {
			if newer(r.Tag) {
				finish(errors.New("В релизе не найден EXE"), "Пакет недоступен")
			} else {
				finish(nil, "Установлена актуальная версия")
			}
			return
		}
		if !install {
			finish(nil, "Доступна новая версия")
			return
		}
		a.mu.Lock()
		a.update.Status = "Скачиваю и проверяю SHA256…"
		a.mu.Unlock()
		p, sum, e := downloadUpdate(ctx, a.root, r)
		if e != nil {
			finish(e, "Загрузка не удалась")
			return
		}
		exe, e := os.Executable()
		if e == nil {
			e = launchInstaller(exe, p, sum)
		}
		if e != nil {
			os.Remove(p)
			finish(e, "Не удалось запустить установщик")
			return
		}
		a.mu.Lock()
		a.update.Status = "Перезапуск для установки…"
		a.mu.Unlock()
		// Keep the new process blocked until our executable exits.
		time.Sleep(500 * time.Millisecond)
		requestExit()
	}()
	return nil
}
func (a *App) previousUpdateResult() string {
	b, e := os.ReadFile(filepath.Join(a.root, "update-result.txt"))
	if e != nil {
		return ""
	}
	return cut(string(b), 350)
}
