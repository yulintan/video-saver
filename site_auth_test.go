package main

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSiteFormAuth(t *testing.T) {
	h := sha256.Sum256([]byte("admin"))
	a := &siteAuth{key: make([]byte, 32), password: h[:]}
	wrapped := a.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	w := httptest.NewRecorder()
	wrapped.ServeHTTP(w, httptest.NewRequest("GET", siteOrigin+"/", nil))
	if w.Code != 303 || w.Header().Get("Location") != "/login" {
		t.Fatal("unauthorized page did not redirect")
	}
	w = httptest.NewRecorder()
	r := httptest.NewRequest("POST", siteOrigin+"/login", strings.NewReader("username=admin&password=admin"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", siteOrigin)
	wrapped.ServeHTTP(w, r)
	cookies := w.Result().Cookies()
	if w.Code != 303 || len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatal("missing secure session cookie")
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", siteOrigin+"/", nil)
	r.AddCookie(cookies[0])
	wrapped.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("valid session rejected")
	}
	w = httptest.NewRecorder()
	wrapped.ServeHTTP(w, httptest.NewRequest("POST", siteOrigin+"/api/resolve", nil))
	if w.Code != 401 {
		t.Fatal("unauthorized API accepted")
	}
}
