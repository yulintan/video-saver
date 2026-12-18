package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

// Keep signed URLs inside the resolver. Neither request carries user credentials.
func downloadMtotech(ctx context.Context, share, path string) error {
	urls, err := mtotechURLs(ctx, share)
	if err != nil {
		return err
	}
	for _, raw := range urls {
		if err := saveFinderMP4(ctx, finderClient, raw, path); err == nil {
			return nil
		}
	}
	return errors.New("no usable mtotech video")
}

var finderClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func mtotechURLs(ctx context.Context, share string) ([]string, error) {
	lookup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"url": share})
	req, err := http.NewRequestWithContext(lookup, http.MethodPost, "https://v.mtotech.com/api/resolve", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := finderClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var result struct {
		OK   bool `json:"ok"`
		Data struct {
			AVC  string `json:"h264_url"`
			HEVC string `json:"h265_url"`
		} `json:"data"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result) != nil || !result.OK {
		return nil, errors.New("mtotech lookup failed")
	}
	cancel()
	var urls []string
	for _, raw := range []string{result.Data.AVC, result.Data.HEVC} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host != "finder.video.qq.com" || u.User != nil {
			continue
		}
		urls = append(urls, raw)
	}
	if len(urls) == 0 {
		return nil, errors.New("missing media URL")
	}
	return urls, nil
}
func saveFinderMP4(ctx context.Context, client *http.Client, raw, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", "https://channels.weixin.qq.com/")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	const limit = 512 << 20
	var header [12]byte
	if res.StatusCode != 200 || res.ContentLength > limit {
		return errors.New("unexpected video response")
	}
	if _, err := io.ReadFull(res.Body, header[:]); err != nil || string(header[4:8]) != "ftyp" {
		return errors.New("missing MP4 header")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(io.MultiReader(bytes.NewReader(header[:]), res.Body), limit+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if n <= 12 || n > limit || (res.ContentLength >= 0 && n != res.ContentLength) {
		return errors.New("invalid video length")
	}
	return closeErr
}
