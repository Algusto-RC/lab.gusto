package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const archiveURL = "https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip"

var setupMu sync.Mutex
var setupMessage = ""
var setupBusy bool

func setupState() (string, bool) {
	setupMu.Lock()
	defer setupMu.Unlock()
	return setupMessage, setupBusy
}
func report(s string) { setupMu.Lock(); setupMessage = s; setupMu.Unlock(); fmt.Println(s) }
func startSetup() {
	setupMu.Lock()
	if setupBusy {
		setupMu.Unlock()
		return
	}
	setupBusy = true
	setupMessage = "Preparando dependências..."
	setupMu.Unlock()
	go func() {
		e := install()
		setupMu.Lock()
		defer setupMu.Unlock()
		setupBusy = false
		if e != nil {
			setupMessage = "Falha: " + e.Error()
		} else {
			setupMessage = "Dependências prontas."
		}
		fmt.Println(setupMessage)
	}()
}
func validTool(p, name string) bool {
	c := exec.Command(p, "-version")
	hide(c)
	b, e := c.Output()
	return e == nil && strings.HasPrefix(string(b), name+" version")
}
func install() error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("download automático destinado ao Windows")
	}
	if p := locate(); p != "" && validTool(p, "ffmpeg") {
		mu.Lock()
		engine = p
		mu.Unlock()
		return nil
	}
	client := &http.Client{Timeout: 20 * time.Minute}
	get := func(url string) (*http.Response, error) {
		r, e := client.Get(url)
		if e != nil {
			return nil, e
		}
		if r.StatusCode != 200 {
			r.Body.Close()
			return nil, fmt.Errorf("HTTP %d", r.StatusCode)
		}
		return r, nil
	}
	report("Obtendo SHA-256 publicado pelo fornecedor...")
	r, e := get(archiveURL + ".sha256")
	if e != nil {
		return e
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, 4096))
	r.Body.Close()
	if e != nil {
		return e
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return fmt.Errorf("checksum ausente")
	}
	expected, e := hex.DecodeString(fields[0])
	if e != nil || len(expected) != 32 {
		return fmt.Errorf("checksum inválido")
	}
	dir := filepath.Join(root, "bin")
	if e = os.MkdirAll(dir, 0755); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(dir, "setup-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	report("Baixando FFmpeg e FFprobe (aprox. 110 MB)...")
	r, e = get(archiveURL)
	if e != nil {
		return e
	}
	defer r.Body.Close()
	f, e := os.Create(filepath.Join(tmp, "download.zip"))
	if e != nil {
		return e
	}
	h := sha256.New()
	buf := make([]byte, 128*1024)
	var total, last int64
	for {
		n, er := r.Body.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > 512<<20 {
				f.Close()
				return fmt.Errorf("download excede limite")
			}
			if _, e = io.MultiWriter(f, h).Write(buf[:n]); e != nil {
				f.Close()
				return e
			}
			if total-last >= 5<<20 {
				report(fmt.Sprintf("Baixando: %.0f MB de %.0f MB", float64(total)/1048576, float64(r.ContentLength)/1048576))
				last = total
			}
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			f.Close()
			return er
		}
	}
	if e = f.Close(); e != nil {
		return e
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), fields[0]) {
		return fmt.Errorf("SHA-256 divergente; arquivo rejeitado")
	}
	report("Integridade confirmada. Extraindo ferramentas...")
	if e = extractTools(filepath.Join(tmp, "download.zip"), tmp); e != nil {
		return e
	}
	for _, n := range []string{"ffmpeg", "ffprobe"} {
		if !validTool(filepath.Join(tmp, n+".exe"), n) {
			return fmt.Errorf("%s bloqueado ou inválido", n)
		}
	}
	for _, n := range []string{"ffprobe.exe", "ffmpeg.exe"} {
		dest := filepath.Join(dir, n)
		if _, e = os.Stat(dest); e == nil {
			if e = os.Remove(dest); e != nil {
				return e
			}
		}
		if e = os.Rename(filepath.Join(tmp, n), dest); e != nil {
			return e
		}
	}
	mu.Lock()
	engine = filepath.Join(dir, "ffmpeg.exe")
	mu.Unlock()
	return nil
}
func extractTools(archive, dir string) error {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return e
	}
	defer z.Close()
	found := map[string]bool{}
	for _, entry := range z.File {
		n := filepath.Base(entry.Name)
		if n != "ffmpeg.exe" && n != "ffprobe.exe" {
			continue
		}
		if found[n] || entry.UncompressedSize64 > 256<<20 {
			return fmt.Errorf("entrada ZIP inválida")
		}
		src, e := entry.Open()
		if e != nil {
			return e
		}
		dst, e := os.OpenFile(filepath.Join(dir, n), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if e != nil {
			src.Close()
			return e
		}
		_, e = io.Copy(dst, io.LimitReader(src, 256<<20))
		src.Close()
		ce := dst.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		found[n] = true
	}
	if !found["ffmpeg.exe"] || !found["ffprobe.exe"] {
		return fmt.Errorf("binários ausentes no ZIP")
	}
	return nil
}
