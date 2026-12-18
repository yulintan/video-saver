package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSnapAnyLocalGuards(t *testing.T) {
	if want := "https://weixin.qq.com/sph/abc"; snapShareURL(want+"?extra=ignored") != want {
		t.Fatal("authorized short link did not normalize")
	}
	for _, url := range []string{"http://weixin.qq.com/sph/abc", "https://weixin.qq.com.example.com/sph/abc", "https://weixin.qq.com@evil.test/sph/abc", "https://weixin.qq.com/sph/abc/def", "https://weixin.qq.com:443/sph/abc"} {
		if snapShareURL(url) != "" {
			t.Fatalf("accepted %s", url)
		}
	}
	if loopbackAddr(":18765") || loopbackAddr("0.0.0.0:18765") || !loopbackAddr("127.0.0.1:18765") {
		t.Fatal("listen guard failed")
	}
	s := &snapanyPrototype{addr: "127.0.0.1:18765"}
	r := httptest.NewRequest("POST", "http://127.0.0.1:18765/api/resolve", nil)
	r.RemoteAddr = "127.0.0.1:12345"
	for _, origin := range []string{"", "https://example.test"} {
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.resolve(w, r, "https://weixin.qq.com/sph/abc")
		if w.Code != http.StatusForbidden {
			t.Fatal("cross-origin request accepted")
		}
	}
	r.Header.Set("X-Forwarded-For", "192.0.2.1")
	if s.local(r) {
		t.Fatal("forwarded request accepted")
	}
}
