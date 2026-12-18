package main

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivateWeChatAuthentication(t *testing.T) {
	const origin = "https://video-saver.yulin.ca"
	d := sha256.Sum256([]byte("test-only-password"))
	p := &snapanyPrototype{dir: t.TempDir(), privateOrigin: origin, mediaPath: "/wechat/video.mp4"}
	h := privateWeChatHandler(origin, d[:], p)
	for _, tc := range []struct {
		method, path, user, password, from string
		want                               int
	}{
		{"GET", "/wechat/", "", "", "", 401},
		{"GET", "/wechat/video.mp4", "", "", "", 401},
		{"POST", "/wechat/resolve", "", "", "", 401},
		{"GET", "/wechat/", "admin", "wrong", "", 401},
		{"GET", "/wechat/", "admin", "test-only-password", "", 200},
		{"POST", "/wechat/resolve", "admin", "test-only-password", "https://other.test", 403},
		{"POST", "/wechat/resolve", "admin", "test-only-password", origin, 400},
		{"GET", "/healthz", "", "", "", 204},
		{"GET", "/", "", "", "", 404},
	} {
		req := httptest.NewRequest(tc.method, origin+tc.path, strings.NewReader(`{"url":"https://example.com"}`))
		if tc.user != "" {
			req.SetBasicAuth(tc.user, tc.password)
		}
		req.Header.Set("Origin", tc.from)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s %s returned %d, expected %d", tc.method, tc.path, w.Code, tc.want)
		}
		if tc.want == http.StatusUnauthorized && w.Header().Get("WWW-Authenticate") == "" {
			t.Error("missing auth challenge")
		}
	}
}
