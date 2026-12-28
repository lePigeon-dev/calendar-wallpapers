package main

import (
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

// Version of the program. Also change it in resources/app.rc.
const appVersion = "1.8.0"

const (
	latestReleaseURL = "https://api.github.com/repos/lepigeon-dev/calendar-wallpapers/releases/latest"
	maxUpdateSize    = 200 << 20
)

type release struct {
	Version string
	URL     string // of the .exe
	SHA256  string // empty if GitHub does not give it
}

// versionNumber turns "v1.8.0" into 10800, or 0 if the text is not a version.
func versionNumber(s string) int {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".")
	if len(parts) > 3 {
		return 0
	}
	n := 0
	for i := 0; i < 3; i++ {
		p := 0
		if i < len(parts) {
			v, err := strconv.Atoi(parts[i])
			if err != nil || v < 0 || v > 99 {
				return 0
			}
			p = v
		}
		n = n*100 + p
	}
	return n
}

func httpGet(address string, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "CalendarWallpapers/"+appVersion)
	res, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", req.URL.Host, res.Status)
	}
	return res, nil
}

// newerRelease returns the latest release if it is newer than this program and
// contains the .exe file.
func newerRelease(address string) (*release, error) {
	res, err := httpGet(address, 30*time.Second)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var r struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil {
		return nil, err
	}
	if versionNumber(r.Tag) <= versionNumber(appVersion) {
		return nil, nil
	}
	for _, a := range r.Assets {
		name := strings.ToLower(a.Name)
		if strings.HasPrefix(name, "calendarwallpapers") && strings.HasSuffix(name, ".exe") {
			sum, _ := strings.CutPrefix(a.Digest, "sha256:")
			return &release{strings.TrimPrefix(r.Tag, "v"), a.URL, sum}, nil
		}
	}
	return nil, nil
}

// downloadUpdate saves the program from a release and checks that it is complete.
func downloadUpdate(r *release, path string) error {
	u, err := url.Parse(r.URL)
	if err != nil {
		return err
	}
	if u.Scheme != "https" || u.Host != "github.com" {
		return errors.New("unexpected download address: " + r.URL)
	}
	return downloadFile(r.URL, r.SHA256, path)
}

func downloadFile(address, sum, path string) error {
	res, err := httpGet(address, 15*time.Minute)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxUpdateSize))
	if err != nil {
		return err
	}
	if len(data) < 2 || data[0] != 'M' || data[1] != 'Z' {
		return errors.New("the downloaded file is not a program")
	}
	if got := sha256.Sum256(data); sum != "" && !strings.EqualFold(sum, hex.EncodeToString(got[:])) {
		return errors.New("the downloaded file is damaged")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", data, 0o755); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
