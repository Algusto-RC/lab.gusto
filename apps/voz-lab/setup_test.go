package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestExtract(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.zip")
	f, _ := os.Create(p)
	z := zip.NewWriter(f)
	for _, n := range []string{"release/bin/ffmpeg.exe", "release/bin/ffprobe.exe", "../../unwanted.txt"} {
		w, _ := z.Create(n)
		w.Write([]byte(n))
	}
	z.Close()
	f.Close()
	if e := extractTools(p, d); e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		if _, e := os.Stat(filepath.Join(d, n)); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := os.Stat(filepath.Join(d, "unwanted.txt")); !os.IsNotExist(e) {
		t.Fatal("unexpected file")
	}
}
