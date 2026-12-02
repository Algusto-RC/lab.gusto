package main

import (
	"archive/tar"
	"compress/bzip2"
	"context"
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
	"time"
)

const neuralRoot = "neural-v2.0.3"
const sherpa = "sherpa-onnx-offline-denoiser"
const releaseRoot = "https://github.com/k2-fsa/sherpa-onnx/releases/download/"
const ambientModel = "dpdfnet2_48khz_hr.onnx"

type asset struct{ path, sha string }

var modelAssets = []asset{
	{"speech-enhancement-models/sherpa-onnx-voxlock-int8.tar.bz2", "bcb947f9e8676d3e963f6048b0088505c84f0843bfdc88cb26dde3264d81570b"},
	{"speech-enhancement-models/" + ambientModel, "0b399f8a58dc4d70d8cd97541f5c39869406145193b957d00a03b66070944928"},
}

func platformAsset() (asset, bool) {
	if runtime.GOARCH != "amd64" {
		return asset{}, false
	}
	switch runtime.GOOS {
	case "windows":
		return asset{"v2.0.3/sherpa-onnx-v2.0.3-win-x64-shared-MT-Release-no-tts.tar.bz2", "e1536db1fcd1dde829f3cf26dfdbf60909aee6984983f6cd16b03b1352ac43fc"}, true
	case "linux":
		return asset{"v2.0.3/sherpa-onnx-v2.0.3-linux-x64-shared-no-tts.tar.bz2", "c16987540bc90cd10bab271023b2dcfb0864892b5af74cb1c9a9c7f1c4efe3af"}, true
	}
	return asset{}, false
}
func engineName() string {
	if runtime.GOOS == "windows" {
		return sherpa + ".exe"
	}
	return sherpa
}
func neuralDir() string { return filepath.Join(root, neuralRoot) }
func neuralFiles(dir string) bool {
	for _, n := range []string{engineName(), "enroll.onnx", "chunk_int8.onnx", ambientModel} {
		x, e := os.Stat(filepath.Join(dir, n))
		if e != nil || x.IsDir() || x.Size() == 0 {
			return false
		}
	}
	return true
}
func neuralReady() bool { return neuralFiles(neuralDir()) }

var neuralMsg string
var neuralBusy bool

func neuralState() (string, bool) {
	setupMu.Lock()
	defer setupMu.Unlock()
	return neuralMsg, neuralBusy
}
func neuralReport(s string) { setupMu.Lock(); neuralMsg = s; setupMu.Unlock() }
func startNeuralSetup() {
	setupMu.Lock()
	if neuralBusy {
		setupMu.Unlock()
		return
	}
	neuralBusy = true
	neuralMsg = "Preparando downloads verificados…"
	setupMu.Unlock()
	go func() {
		err := installNeural()
		setupMu.Lock()
		defer setupMu.Unlock()
		neuralBusy = false
		if err == nil {
			neuralMsg = "Pacote neural pronto."
			return
		}
		neuralMsg = "Não foi possível preparar o pacote neural: " + err.Error()
	}()
}
func fetchAsset(client *http.Client, a asset, path string) error {
	resp, e := client.Get(releaseRoot + a.path)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("GitHub respondeu HTTP %d", resp.StatusCode)
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 160<<20))
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if n == 160<<20 || hex.EncodeToString(h.Sum(nil)) != a.sha {
		return fmt.Errorf("integridade do download não confirmada: %s", filepath.Base(a.path))
	}
	return nil
}

// Only exact basenames from authenticated archive bytes are extracted. Nothing is written using archive paths.
func extractNeural(archive, out string, pick func(string) bool) error {
	f, e := os.Open(archive)
	if e != nil {
		return e
	}
	defer f.Close()
	tr := tar.NewReader(bzip2.NewReader(f))
	seen := map[string]bool{}
	for {
		h, e := tr.Next()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		n := filepath.Base(h.Name)
		if h.Typeflag != tar.TypeReg || !pick(h.Name) || seen[n] {
			continue
		}
		if h.Size <= 0 || h.Size > 150<<20 {
			return fmt.Errorf("tamanho de entrada inválido")
		}
		dst, e := os.OpenFile(filepath.Join(out, n), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if e != nil {
			return e
		}
		_, e = io.CopyN(dst, tr, h.Size)
		ce := dst.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		seen[n] = true
	}
}
func installNeural() error {
	if neuralReady() {
		return nil
	}
	a, ok := platformAsset()
	if !ok {
		return fmt.Errorf("sistema ou arquitetura não suportada")
	}
	tmp, e := os.MkdirTemp(root, "neural-setup-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "ready")
	if e = os.Mkdir(out, 0700); e != nil {
		return e
	}
	client := &http.Client{Timeout: 12 * time.Minute}
	pack := filepath.Join(tmp, "runtime.tar.bz2")
	neuralReport("1 de 3 · Baixando motor neural (aprox. 30 MB)…")
	if e = fetchAsset(client, a, pack); e != nil {
		return e
	}
	if e = extractNeural(pack, out, func(s string) bool {
		n := filepath.Base(s)
		d := filepath.Base(filepath.Dir(s))
		if n == engineName() && d == "bin" {
			return true
		}
		if runtime.GOOS == "windows" {
			return d == "bin" && (n == "onnxruntime.dll" || n == "onnxruntime_providers_shared.dll")
		}
		return d == "lib" && (n == "libonnxruntime.so" || strings.HasPrefix(n, "libonnxruntime.so.") || n == "libonnxruntime_providers_shared.so")
	}); e != nil {
		return e
	}
	// Linux's archive may contain versioned soft links. The actual ELF library is kept beside the executable.
	neuralReport("2 de 3 · Baixando modelo Voz principal (aprox. 73 MB)…")
	pack = filepath.Join(tmp, "voice.tar.bz2")
	if e = fetchAsset(client, modelAssets[0], pack); e != nil {
		return e
	}
	if e = extractNeural(pack, out, func(s string) bool {
		n := filepath.Base(s)
		return n == "enroll.onnx" || n == "chunk_int8.onnx"
	}); e != nil {
		return e
	}
	neuralReport("3 de 3 · Baixando modelo Ruído ambiente (aprox. 11 MB)…")
	if e = fetchAsset(client, modelAssets[1], filepath.Join(out, ambientModel)); e != nil {
		return e
	}
	if !neuralFiles(out) {
		return fmt.Errorf("pacote neural incompleto")
	}
	if e = neuralCmd(context.Background(), out, "--help"); e != nil {
		// Kaldi ParseOptions uses exit 0 for help; fail on missing runtime DLLs.
		return fmt.Errorf("motor indisponível: %w", e)
	}
	if e = os.RemoveAll(neuralDir()); e != nil {
		return e
	}
	return os.Rename(out, neuralDir())
}
func neuralCmd(ctx context.Context, dir string, args ...string) error {
	c := exec.CommandContext(ctx, filepath.Join(dir, engineName()), args...)
	hide(c)
	if runtime.GOOS == "linux" {
		c.Env = append(os.Environ(), "LD_LIBRARY_PATH="+dir)
	}
	b, e := c.CombinedOutput()
	if e != nil {
		s := strings.TrimSpace(string(b))
		if len(s) > 1900 {
			s = s[len(s)-1900:]
		}
		return fmt.Errorf("%v: %s", e, s)
	}
	return nil
}
func applyNeural(ctx context.Context, bin, dir, input string, form *http.Request, isolate, ambient bool, strength int) (string, error) {
	rt := neuralDir()
	raw := filepath.Join(dir, "neural-input.wav")
	ref := filepath.Join(dir, "neural-ref.wav")
	matched := filepath.Join(dir, "matched.wav")
	clean := filepath.Join(dir, "ambient-clean.wav")
	mixed := filepath.Join(dir, "neural-result.wav")
	sampleRate := "48000"
	if isolate {
		sampleRate = "16000"
	}
	if e := run(bin, dir, "-i", input, "-map", "0:a:0", "-vn", "-ac", "1", "-ar", sampleRate, "-c:a", "pcm_s16le", raw); e != nil {
		return "", fmt.Errorf("preparação do áudio: %w", e)
	}
	if isolate {
		src, _, e := form.FormFile("reference")
		if e != nil {
			return "", fmt.Errorf("selecione uma amostra da voz principal")
		}
		defer src.Close()
		p := filepath.Join(dir, "reference-upload")
		dst, e := os.Create(p)
		if e != nil {
			return "", e
		}
		n, e := io.Copy(dst, io.LimitReader(src, (50<<20)+1))
		ce := dst.Close()
		if e != nil {
			return "", e
		}
		if ce != nil {
			return "", ce
		}
		if n > 50<<20 {
			return "", fmt.Errorf("amostra excede 50 MB")
		}
		if e = run(bin, dir, "-i", p, "-map", "0:a:0", "-t", "15", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", ref); e != nil {
			return "", fmt.Errorf("não consegui ler a amostra de voz: %w", e)
		}
		info, e := os.Stat(ref)
		if e != nil || info.Size() < 96044 {
			return "", fmt.Errorf("a referência precisa ter pelo menos 3 segundos; use de 5 a 15 segundos só com a pessoa que deseja manter")
		}
		e = neuralCmd(ctx, rt, "--num-threads=2", "--speech-denoiser-voxlock-enroll-model="+filepath.Join(rt, "enroll.onnx"), "--speech-denoiser-voxlock-chunk-model="+filepath.Join(rt, "chunk_int8.onnx"), "--speech-denoiser-voxlock-voice-sample="+ref, "--input-wav="+raw, "--output-wav="+matched)
		if e != nil {
			return "", fmt.Errorf("isolamento de voz: %w", e)
		}
		raw = matched
	}
	if !ambient {
		return raw, nil
	}
	if e := neuralCmd(ctx, rt, "--num-threads=2", "--speech-denoiser-dpdfnet-model="+filepath.Join(rt, ambientModel), "--input-wav="+raw, "--output-wav="+clean); e != nil {
		return "", fmt.Errorf("redução de ruído ambiente: %w", e)
	}
	if strength == 100 {
		return clean, nil
	}
	blend := fmt.Sprintf("[0:a][1:a]amix=inputs=2:duration=first:normalize=0:weights='%.2f %.2f'", 1-float64(strength)/100, float64(strength)/100)
	if e := run(bin, dir, "-i", raw, "-i", clean, "-filter_complex", blend, "-ar", "48000", "-c:a", "pcm_s24le", mixed); e != nil {
		return "", e
	}
	return mixed, nil
}
