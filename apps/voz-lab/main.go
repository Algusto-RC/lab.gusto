package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

//go:embed index.html
var page string
var root, work, token, engine string
var mu sync.Mutex

func id() string { b := make([]byte, 16); rand.Read(b); return hex.EncodeToString(b) }
func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, e any) { respond(w, map[string]any{"error": fmt.Sprint(e)}) }
func locate() string {
	n := "ffmpeg"
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	for _, p := range []string{filepath.Join(root, "bin", n), filepath.Join(root, n)} {
		if s, e := os.Stat(p); e == nil && !s.IsDir() && validTool(p, "ffmpeg") {
			return p
		}
	}
	p, _ := exec.LookPath(n)
	if p != "" && validTool(p, "ffmpeg") {
		return p
	}
	return ""
}
func getEngine() string { mu.Lock(); defer mu.Unlock(); return engine }
func num(s string, def, lo, hi int) int {
	n, e := strconv.Atoi(s)
	if e != nil {
		return def
	}
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}
func filters(noise, clarity int, comp, norm bool, target int, ai bool) string {
	f := []string{"highpass=f=75"}
	if noise > 0 {
		if ai {
			f = append(f, fmt.Sprintf("arnndn=m=voice.rnnn:mix=%.2f", float64(noise)/100))
		} else {
			f = append(f, fmt.Sprintf("afftdn=nr=%.2f:nf=-50:tn=1:gs=5", float64(noise)*.18))
		}
	}
	if clarity > 0 {
		f = append(f, fmt.Sprintf("equalizer=f=300:t=q:w=1:g=%.2f", -float64(clarity)*.04), fmt.Sprintf("equalizer=f=3200:t=q:w=1:g=%.2f", float64(clarity)*.035))
	}
	if comp {
		f = append(f, "acompressor=threshold=0.125:ratio=2.5:attack=10:release=150:knee=2.5")
	}
	if norm {
		f = append(f, fmt.Sprintf("loudnorm=I=%d:TP=-1.5:LRA=7", target))
	}
	f = append(f, "aresample=48000")
	return strings.Join(f, ",")
}
func run(bin, dir string, args ...string) error {
	c := exec.Command(bin, append([]string{"-hide_banner", "-nostdin", "-y", "-loglevel", "error"}, args...)...)
	c.Dir = dir
	hide(c)
	b, e := c.CombinedOutput()
	if e != nil {
		return fmt.Errorf("%v: %s", e, string(b))
	}
	return nil
}
func main() {
	exe, _ := os.Executable()
	root = filepath.Dir(exe)
	if p := os.Getenv("VOZLAB_ROOT"); p != "" {
		if abs, e := filepath.Abs(p); e == nil {
			root = abs
		}
	}
	var e error
	work, e = os.MkdirTemp("", "vozlab-")
	if e != nil {
		panic(e)
	}
	defer os.RemoveAll(work)
	token = id()
	engine = locate()
	if engine != "" && !validTool(engine, "ffmpeg") {
		engine = ""
	}
	if engine == "" && runtime.GOOS == "windows" {
		startSetup()
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		panic(e)
	}
	base := "http://" + ln.Addr().String() + "/" + token + "/"
	mux := http.NewServeMux()
	prefix := "/" + token + "/"
	mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		path := strings.TrimPrefix(r.URL.Path, prefix)
		switch path {
		case "":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, page)
		case "status":
			_, err := os.Stat(filepath.Join(root, "models", "voice.rnnn"))
			msg, busy := setupState()
			neuralMsg, neuralBusy := neuralState()
			respond(w, map[string]any{"engine": getEngine(), "ai": err == nil, "root": root, "setupMessage": msg, "setupBusy": busy, "neuralBusy": neuralBusy, "neuralMessage": neuralMsg, "neuralReady": neuralReady()})
		case "neural":
			if r.Method != "POST" {
				http.Error(w, "method", 405)
				return
			}
			startNeuralSetup()
			respond(w, map[string]bool{"ok": true})
		case "install":
			if r.Method != "POST" {
				http.Error(w, "method", 405)
				return
			}
			startSetup()
			respond(w, map[string]bool{"ok": true})
		case "engine":
			if r.Method != "POST" {
				http.Error(w, "method", 405)
				return
			}
			var v struct{ Path string }
			if json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&v) != nil {
				fail(w, "Caminho inválido")
				return
			}
			p := strings.Trim(strings.TrimSpace(v.Path), "\"")
			if !filepath.IsAbs(p) {
				fail(w, "Use o caminho completo do FFmpeg")
				return
			}
			c := exec.Command(p, "-version")
			hide(c)
			b, e := c.Output()
			if e != nil || !strings.HasPrefix(string(b), "ffmpeg version") {
				fail(w, "FFmpeg inválido ou bloqueado")
				return
			}
			mu.Lock()
			engine = p
			mu.Unlock()
			respond(w, map[string]any{"engine": p})
		case "process":
			if r.Method != "POST" {
				http.Error(w, "method", 405)
				return
			}
			bin := getEngine()
			if bin == "" {
				fail(w, "Configure o FFmpeg primeiro.")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 20<<30)
			if e := r.ParseMultipartForm(8 << 20); e != nil {
				fail(w, e)
				return
			}
			defer r.MultipartForm.RemoveAll()
			src, h, e := r.FormFile("file")
			if e != nil {
				fail(w, e)
				return
			}
			defer src.Close()
			ext := strings.ToLower(filepath.Ext(h.Filename))
			if !strings.Contains("|.mp4|.mov|.mkv|.m4v|.webm|.wav|.mp3|.m4a|.aac|.flac|", "|"+ext+"|") || ext == "" {
				fail(w, "Formato não suportado")
				return
			}
			job := id()
			dir := filepath.Join(work, job)
			if e = os.Mkdir(dir, 0700); e != nil {
				fail(w, e)
				return
			}
			keep := false
			defer func() {
				if !keep {
					os.RemoveAll(dir)
				}
			}()
			input := filepath.Join(dir, "original"+ext)
			dst, e := os.Create(input)
			if e != nil {
				fail(w, e)
				return
			}
			_, e = io.Copy(dst, src)
			dst.Close()
			if e != nil {
				fail(w, e)
				return
			}
			defer func() {
				for _, n := range []string{"original" + ext, "neural-input.wav", "neural-ref.wav", "reference-upload", "matched.wav", "ambient-clean.wav", "neural-result.wav"} {
					_ = os.Remove(filepath.Join(dir, n))
				}
			}()
			strength := num(r.FormValue("noise"), 35, 0, 100)
			isolate := r.FormValue("isolate") == "true"
			ambient := r.FormValue("ambient") == "neural" && strength > 0
			audioIn := input
			if isolate || ambient {
				if !neuralReady() {
					fail(w, "Prepare o pacote neural antes de processar.")
					return
				}
				audioIn, e = applyNeural(r.Context(), bin, dir, input, r, isolate, ambient, strength)
				if e != nil {
					fail(w, e)
					return
				}
			}
			ai := !ambient && r.FormValue("ai") == "true"
			if ambient {
				strength = 0
			}
			if ai {
				b, e := os.ReadFile(filepath.Join(root, "models", "voice.rnnn"))
				if e != nil {
					fail(w, "Modelo IA não instalado")
					return
				}
				os.WriteFile(filepath.Join(dir, "voice.rnnn"), b, 0600)
				defer os.Remove(filepath.Join(dir, "voice.rnnn"))
			}
			f := filters(strength, num(r.FormValue("clarity"), 25, 0, 100), r.FormValue("comp") == "true", r.FormValue("norm") == "true", num(r.FormValue("target"), -16, -24, -12), ai)
			mode := r.FormValue("mode")
			outExt := ".wav"
			args := []string{"-i", audioIn, "-map", "0:a:0", "-af", f, "-c:a", "pcm_s24le"}
			if mode == "video" && strings.Contains("|.mp4|.mov|.mkv|.m4v|.webm|", "|"+ext+"|") {
				outExt = ext
				if ext == ".m4v" {
					outExt = ".mp4"
				}
				if ext == ".webm" {
					outExt = ".mkv"
				}
				args = []string{"-i", input}
				mapAudio := "0:a:0"
				if audioIn != input {
					args = append(args, "-i", audioIn)
					mapAudio = "1:a:0"
				}
				args = append(args, "-map", "0:v:0", "-map", mapAudio, "-map_metadata", "0", "-c:v", "copy", "-af", f, "-c:a", "aac", "-b:a", "256k")
			}
			out := filepath.Join(dir, "treated"+outExt)
			if e = run(bin, dir, append(args, out)...); e != nil {
				fail(w, e)
				return
			}
			start := num(r.FormValue("start"), 0, 0, 86400)
			for _, p := range []struct{ in, name string }{{input, "before.wav"}, {out, "after.wav"}} {
				_ = run(bin, dir, "-ss", strconv.Itoa(start), "-i", p.in, "-t", "15", "-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", filepath.Join(dir, p.name))
			}
			keep = true
			respond(w, map[string]any{"url": "out/" + job + "/treated" + outExt, "name": strings.TrimSuffix(h.Filename, ext) + "_vozlab" + outExt, "before": "out/" + job + "/before.wav", "after": "out/" + job + "/after.wav"})
		case "quit":
			if r.Method == "POST" {
				respond(w, map[string]bool{"ok": true})
				go func() { ln.Close() }()
			}
		default:
			if strings.HasPrefix(path, "out/") {
				parts := strings.Split(path, "/")
				if len(parts) == 3 && len(parts[1]) == 32 && (strings.HasPrefix(parts[2], "treated.") || parts[2] == "before.wav" || parts[2] == "after.wav") && !strings.Contains(parts[2], "\\") {
					http.ServeFile(w, r, filepath.Join(work, parts[1], parts[2]))
					return
				}
			}
			http.NotFound(w, r)
		}
	})
	fmt.Println("Voz Lab — mantenha esta janela aberta.\n", base)
	if os.Getenv("VOZLAB_NO_BROWSER") == "" {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("rundll32", "url.dll,FileProtocolHandler", base)
		} else {
			c = exec.Command("xdg-open", base)
		}
		c.Start()
	}
	http.Serve(ln, mux)
}
