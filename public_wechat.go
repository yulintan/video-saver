package main

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"sync"
	"time"
)

var mediaLinks sync.Map
var pending = make(chan struct{}, 64)

func resolvePublicWeChat(w http.ResponseWriter, r *http.Request, share string) {
	w.Header().Set("Cache-Control", "no-store")
	if share == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请使用 https://weixin.qq.com/sph/ 分享链接"})
		return
	}
	select {
	case pending <- struct{}{}:
	default:
		http.Error(w, "busy", 429)
		return
	}
	urls, err := mtotechURLs(r.Context(), share)
	if err != nil {
		<-pending
		writeJSON(w, 502, map[string]any{"ok": false, "error": "mtotech 解析失败，请稍后再试"})
		return
	}
	id := rand.Text()
	mediaLinks.Store(id, urls)
	time.AfterFunc(10*time.Minute, func() { mediaLinks.Delete(id); <-pending })
	writeJSON(w, 200, map[string]any{"ok": true, "platform": "wechat", "provider": "mtotech", "videoUrl": "/wechat/media/" + id})
}
func servePublicMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	v, ok := mediaLinks.Load(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	for _, raw := range v.([]string) {
		req, err := http.NewRequestWithContext(ctx, r.Method, raw, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Referer", "https://channels.weixin.qq.com/")
		if rng := r.Header.Get("Range"); rng != "" {
			req.Header.Set("Range", rng)
		}
		res, err := finderClient.Do(req)
		if err != nil {
			continue
		}
		if res.StatusCode != 200 && res.StatusCode != 206 {
			res.Body.Close()
			continue
		}
		defer res.Body.Close()
		for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
			if val := res.Header.Get(k); val != "" {
				w.Header().Set(k, val)
			}
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
		return
	}
	http.Error(w, "media unavailable", 502)
}
