package main

import (
	"html"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"video-saver/hongguo"
)

type hgTransport func(*http.Request) (*http.Response, error)

func (f hgTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestHongguo(t *testing.T) {
	b, _ := newBridge("https://example.org", "https://example.org")
	const link = "https://novelquickapp.com/s/IFGhT9oymSk/"
	const media = "https://v3-share.qznovel.com/movie/?a=1&b=2"
	const movie = "0000ftypisom0000"
	dest := t.TempDir()
	redirect := "https://novelquickapp.com/hongguo/ug/pages/video-animation-share"
	b.client.Transport = hgTransport(func(r *http.Request) (*http.Response, error) {
		h := http.Header{}
		status := 200
		data := ""
		switch r.URL.String() {
		case link:
			status = 302
			h.Set("Location", redirect)
		case "https://novelquickapp.com/hongguo/ug/pages/video-animation-share":
			data = html.EscapeString(`{"series_data":{"play_url":"` + media + `"}}`)
		case media:
			data = movie
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(data)), ContentLength: int64(len(data))}, nil
	})
	v, e := b.download(t.Context(), "点击链接打开👉"+link+" 红果", dest)
	if e != nil || v.Platform != "hongguo" {
		t.Fatal(e)
	}
	data, e := os.ReadFile(v.FilePath)
	if e != nil || string(data) != movie {
		t.Fatal("wrong clip")
	}
	redirect = "https://example.org/hongguo/"
	if _, e = b.resolve(t.Context(), link); e == nil {
		t.Fatal("accepted external redirect")
	}
	for _, bad := range []string{"", "http://v3-share.qznovel.com/x", "https://v3-share.qznovel.com.example.org/x", "https://v3-share.qznovel.com@localhost/x"} {
		if _, e := hongguo.Clip(`{"series_data":{"play_url":"` + bad + `"}}`); e == nil {
			t.Fatal("accepted invalid source")
		}
	}
}
