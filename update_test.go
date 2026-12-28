package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionNumber(t *testing.T) {
	for s, want := range map[string]int{"v1.8.0": 10800, "1.10": 11000, "2": 20000, "v1.7.12": 10712, "beta": 0, "1.2.3.4": 0} {
		if got := versionNumber(s); got != want {
			t.Errorf("%s: %d", s, got)
		}
	}
}

func TestUpdate(t *testing.T) {
	program := []byte("MZ new program")
	sum := sha256.Sum256(program)
	tag, asset := "v99.0.0", "CalendarWallpapers.exe"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":%q,"assets":[{"name":"LICENSE.txt","browser_download_url":"x"},{"name":%q,"browser_download_url":"https://github.com/a","digest":"sha256:%s"}]}`, tag, asset, hex.EncodeToString(sum[:]))
		case "/file":
			w.Write(program)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	r, err := newerRelease(s.URL + "/latest")
	if err != nil || r == nil || r.Version != "99.0.0" {
		t.Fatal(r, err)
	}
	path := filepath.Join(t.TempDir(), "update", "new.exe")
	if err := downloadFile(s.URL+"/file", r.SHA256, path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != string(program) {
		t.Fatal("wrong content")
	}
	if downloadFile(s.URL+"/file", "00", path) == nil {
		t.Fatal("damaged file accepted")
	}
	if downloadUpdate(&release{"1", "https://example.com/a.exe", ""}, path) == nil {
		t.Fatal("foreign address accepted")
	}
	tag = "v" + appVersion
	if r, err := newerRelease(s.URL + "/latest"); r != nil || err != nil {
		t.Fatal("same version offered", r, err)
	}
	tag, asset = "v99.0.0", "Source.zip"
	if r, _ := newerRelease(s.URL + "/latest"); r != nil {
		t.Fatal("release without a program offered")
	}
	if _, err := newerRelease(s.URL + "/missing"); err == nil {
		t.Fatal("no error")
	}
}
