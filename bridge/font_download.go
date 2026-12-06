package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
)

func fontLibrary() string { return filepath.Join(config.SysDir(), "mobile-fonts") }

var googleFontSource = regexp.MustCompile(`url\((https://fonts\.gstatic\.com/[^)]+)\)`)
var unsafeFontName = regexp.MustCompile(`[^\pL\pN._ -]+`)

func fetchFontBytes(ctx context.Context, address string, limit int64) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, fmt.Errorf("invalid HTTPS URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("font download too large")
	}
	return data, err
}

func downloadAppearanceFont(ctx context.Context, family, address string) (string, error) {
	name := family
	if address == "" {
		if !appearanceFamily.MatchString(family) {
			return "", os.ErrInvalid
		}
		css, err := fetchFontBytes(ctx, "https://fonts.googleapis.com/css?family="+url.QueryEscape(family), 256<<10)
		if err != nil {
			return "", err
		}
		match := googleFontSource.FindSubmatch(css)
		if len(match) != 2 {
			return "", os.ErrInvalid
		}
		address = string(match[1])
	} else {
		u, err := url.Parse(address)
		if err != nil {
			return "", err
		}
		name = filepath.Base(u.Path)
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	data, err := fetchFontBytes(ctx, address, 16<<20)
	if err != nil {
		return "", err
	}
	ext := ""
	for head, suffix := range map[string]string{"wOFF": ".woff", "wOF2": ".woff2", "OTTO": ".otf", "\x00\x01\x00\x00": ".ttf"} {
		if bytes.HasPrefix(data, []byte(head)) {
			ext = suffix
			break
		}
	}
	if ext == "" {
		return "", os.ErrInvalid
	}
	name = unsafeFontName.ReplaceAllString(name, "_")
	if name == "" || len(name) > 130 {
		name = "Font"
	}
	digest := sha256.Sum256(data)
	filename := fmt.Sprintf("%s-%x%s", name, digest[:5], ext)
	if err := os.MkdirAll(fontLibrary(), 0700); err != nil {
		return "", err
	}
	err = config.AtomicWriteFile(filepath.Join(fontLibrary(), filename), data, 0600)
	return "@fonts/" + filename, err
}
