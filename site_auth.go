package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const siteCookie = "__Host-video-saver"
const siteOrigin = "https://video-saver.yulin.ca"

type siteAuth struct{ key, password []byte }

func configuredSiteAuth() (*siteAuth, error) {
	k, e := hex.DecodeString(os.Getenv("VIDEO_SAVER_SESSION_KEY"))
	if e != nil || len(k) != 32 {
		return nil, fmt.Errorf("site session key must be 32 bytes")
	}
	p, e := hex.DecodeString(os.Getenv("VIDEO_SAVER_PASSWORD_HASH"))
	if e != nil || len(p) != 32 {
		return nil, fmt.Errorf("invalid site password hash")
	}
	return &siteAuth{key: k, password: p}, nil
}
func (a *siteAuth) signature(value string) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}
func (a *siteAuth) issue(now time.Time) string {
	value := strconv.FormatInt(now.Add(7*24*time.Hour).Unix(), 10)
	return value + "." + a.signature(value)
}
func (a *siteAuth) valid(r *http.Request, now time.Time) bool {
	c, e := r.Cookie(siteCookie)
	if e != nil {
		return false
	}
	value, sig, ok := strings.Cut(c.Value, ".")
	if !ok || len(sig) != 64 || !hmac.Equal([]byte(sig), []byte(a.signature(value))) {
		return false
	}
	until, e := strconv.ParseInt(value, 10, 64)
	return e == nil && until > now.Unix()
}
func (a *siteAuth) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		now := time.Now()
		if r.URL.Path == "/healthz" && (r.Method == "GET" || r.Method == "HEAD") {
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/login" {
			if r.Method == "GET" || r.Method == "HEAD" {
				a.loginPage(w, 200, false)
				return
			}
			if r.Method != "POST" {
				http.Error(w, "Method not allowed", 405)
				return
			}
			if o := r.Header.Get("Origin"); o != "" && o != siteOrigin {
				http.Error(w, "Bad origin", 403)
				return
			}
			if ref := r.Referer(); ref != "" {
				u, e := url.Parse(ref)
				if e != nil || u.Scheme+"://"+u.Host != siteOrigin {
					http.Error(w, "Bad origin", 403)
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			if r.ParseForm() != nil {
				a.loginPage(w, 400, true)
				return
			}
			sum := sha256.Sum256([]byte(r.PostFormValue("password")))
			if !hmac.Equal(sum[:], a.password) || r.PostFormValue("username") != "admin" {
				a.loginPage(w, 401, true)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: siteCookie, Value: a.issue(now), Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 604800})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !a.valid(r, now) {
			if r.Method == "GET" && (r.URL.Path == "/" || r.URL.Path == "/wechat/" || r.URL.Path == "/wechat") {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
			writeJSON(w, 401, map[string]any{"ok": false, "error": "请先登录 Video Saver"})
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (a *siteAuth) loginPage(w http.ResponseWriter, status int, bad bool) {
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	msg := ""
	if bad {
		msg = "<p role=alert>用户名或密码不对。</p>"
	}
	fmt.Fprint(w, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>登录 Video Saver</title><style>body{max-width:360px;margin:12vh auto;padding:0 22px;font:17px system-ui}label{display:block;margin:15px 0}input,button{box-sizing:border-box;width:100%;margin-top:6px;padding:12px;font:inherit;border:1px solid #aaa;border-radius:8px}button{background:#d91a45;color:white;border:0}</style><h2>登录 Video Saver</h2>`, msg, `<form method="post" action="/login"><label>用户名<input name="username" value="admin" autocomplete="username" required></label><label>密码<input type="password" name="password" autocomplete="current-password" required></label><button>登录</button></form></html>`)
}
