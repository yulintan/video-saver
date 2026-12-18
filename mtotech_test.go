package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMtotech(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	const mp4 = "0000ftypisom-video"
	for _, tc := range []string{"ok", "unsafe", "redirect", "html", "fallback", "live"} {
		t.Run(tc, func(t *testing.T) {
			http.DefaultTransport = old
			if tc == "live" && os.Getenv("TEST_MTOTECH_LIVE") != "1" {
				t.Skip()
			}
			dir := t.TempDir()
			if tc != "live" {
				http.DefaultTransport = transportFunc(func(r *http.Request) *http.Response {
					if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
						t.Fatal("credentials forwarded")
					}
					status := 200
					h := make(http.Header)
					body := mp4
					switch r.URL.Host {
					case "v.mtotech.com":
						body = `{"ok":true,"data":{"h264_url":"https://finder.video.qq.com/file"}}`
						if tc == "unsafe" {
							body = strings.Replace(body, "qq.com", "qq.com.invalid", 1)
						}
						if tc == "fallback" {
							status = 503
						}
					case "finder.video.qq.com":
						if tc == "redirect" {
							status = 302
							h.Set("Location", "https://example.org/")
						}
						if tc == "html" {
							body = "<html>invalid</html>"
						}
					default:
						t.Fatal("unexpected host")
					}
					return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
				})
			}
			const share = "https://weixin.qq.com/sph/AxqYXLXkre"
			if tc == "unsafe" || tc == "redirect" || tc == "html" {
				f, _ := os.CreateTemp(dir, "tmp")
				f.Close()
				if downloadMtotech(t.Context(), share, f.Name()) == nil {
					t.Fatal("accepted invalid response")
				}
				return
			}
			// Stub the browser helper so tests never submit a link to SnapAny.
			t.Setenv("PATH", dir)
			if tc == "fallback" {
				if err := os.WriteFile(filepath.Join(dir, "node"), []byte("#!/bin/bash\nprintf '0000ftypisom-video' > \"$TMPDIR\"/incoming-*.mp4\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			const origin = "https://private.test"
			p := snapanyPrototype{dir: dir, privateOrigin: origin, mediaPath: "/wechat/video.mp4"}
			req := httptest.NewRequest("POST", origin+"/wechat/resolve", nil)
			req.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			p.resolve(w, req, share)
			var result struct{ Provider, VideoURL string }
			want := "mtotech"
			if tc == "fallback" {
				want = "snapany"
			}
			if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Provider != want {
				t.Fatal(w.Body.String())
			}
			req = httptest.NewRequest("GET", origin+result.VideoURL, nil)
			req.Header.Set("Range", "bytes=4-7")
			w = httptest.NewRecorder()
			p.serveVideo(w, req)
			if w.Code != 206 || w.Body.String() != "ftyp" {
				t.Fatal("range failed")
			}
			t.Log(result.Provider, w.Header().Get("Content-Range"))
		})
	}
}
