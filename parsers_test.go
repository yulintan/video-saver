package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) *http.Response

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestResolve(t *testing.T) {
	t.Setenv("YUANBAO_COOKIE", "test=fixture")
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transportFunc(func(r *http.Request) *http.Response {
		var body string
		if r.URL.Host != "yuanbao.tencent.com" && r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected cookie")
		}
		switch r.URL.Host {
		case "yuanbao.tencent.com":
			if r.Header.Get("Cookie") != "test=fixture" {
				t.Fatal("missing fixture")
			}
			var payload struct {
				Type  string `json:"type"`
				URL   string `json:"url"`
				Scene int    `json:"scene"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
				payload.Type != "video_channel_url" || payload.Scene != 1 ||
				payload.URL != "https://weixin.qq.com/sph/test" {
				t.Fatal("invalid Yuanbao video-channel request")
			}
			body = `{"data":{"wx_export_id":"wrong","playable_url":"https://channels.weixin.qq.com/?token=test&eid=correct"}}`
		case "channels.weixin.qq.com":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"exportId":"correct"`) {
				t.Fatal("wrong eid")
			}
			body = `{"data":{"feedInfo":{"h264VideoInfo":{"videoUrl":"https://finder.video.qq.com/a"}}}}`
		case "xhslink.com":
			body = `<script>window.__INITIAL_STATE__={"stream":{"h264":[{"height":360,"masterUrl":"https://a.xhscdn.com/b.mp4"},{"height":720,"masterUrl":"https://a.xhscdn.com/a.mp4"}]}}</script>`
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Request: r, Body: io.NopCloser(strings.NewReader(body))}
	})
	for _, c := range []struct{ link, platform, want string }{
		{"https://weixin.qq.com/sph/test", "wechat", "https://finder.video.qq.com/a"},
		{"https://xhslink.com/o/test", "xiaohongshu", "https://a.xhscdn.com/a.mp4"},
	} {
		w := httptest.NewRecorder()
		apiResolve(w, httptest.NewRequest("POST", "/api/resolve", strings.NewReader(`{"url":"`+c.link+`"}`)))
		var result struct {
			OK                 bool
			Platform, VideoURL string
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.OK || result.Platform != c.platform {
			t.Fatal(c.platform)
		}
		u, err := url.Parse(result.VideoURL)
		if err != nil || u.Path != "/proxy" {
			t.Fatal("proxy path")
		}
		raw, _ := base64.RawURLEncoding.DecodeString(u.Query().Get("u"))
		if string(raw) != c.want {
			t.Fatal("wrong video")
		}
	}
}

func TestParseXHSPrimaryNote(t *testing.T) {
	const normal = `<script>window.__INITIAL_STATE__={"noteData":{"data":{"noteData":{"type":"normal","imageList":[{}]},"userOtherNotesData":[{"masterUrl":"https://sns-video-bd.xhscdn.com/other.mp4"}]}}}; </script>`
	if got, err := parseXHSVideoHTML(normal); got != "" || err == nil || err.Error() != "这条小红书笔记是图文，没有视频。请粘贴视频笔记的分享链接" {
		t.Fatalf("photo note was not rejected: %q, %v", got, err)
	}
	const video = `<script>window.__INITIAL_STATE__={"noteData":{"data":{"noteData":{"type":"video","video":{"media":{"stream":{"h264":[{"height":1280,"masterUrl":"https://sns-video-bd.xhscdn.com/exact.mp4"}]}}}},"userOtherNotesData":[{"height":4000,"masterUrl":"https://sns-video-bd.xhscdn.com/other.mp4"}]}}}; </script>`
	if got, err := parseXHSVideoHTML(video); got != "https://sns-video-bd.xhscdn.com/exact.mp4" || err != nil {
		t.Fatalf("wanted current note's media, got %q, %v", got, err)
	}
}

func TestXHSRedNoteVideoHost(t *testing.T) {
	for _, tc := range []struct {
		raw    string
		status int
	}{
		{"https://sns-v28.rednotecdn.com/sample.mp4", 200},
		{"https://sns-video-bd.xhscdn.com/sample.mp4", 200},
		{"https://sns-v28.rednotecdn.com.attacker.test/sample.mp4", 403},
		{"https://sns-v28.rednotecdn.com:8443/sample.mp4", 403},
		{"https://example.rednotecdn.com/sample.mp4", 403},
	} {
		u, _ := url.Parse(tc.raw)
		if allowedXHSMedia(u) != (tc.status == 200) {
			t.Fatalf("unexpected allowlist decision for %s", tc.raw)
		}
	}
}
