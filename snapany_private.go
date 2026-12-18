package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"time"
)

func privateWeChatHandler(origin string, digest []byte, p *snapanyPrototype) http.Handler {
	mux := http.NewServeMux()
	guard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			user, password, ok := r.BasicAuth()
			actual := sha256.Sum256([]byte(password))
			valid := subtle.ConstantTimeCompare(actual[:], digest) == 1
			if !ok || user != "admin" || !valid {
				w.Header().Set("WWW-Authenticate", `Basic realm="Video Saver Private", charset="UTF-8"`)
				http.Error(w, "Authentication required", http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /wechat", guard(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/wechat/", http.StatusTemporaryRedirect)
	}))
	mux.HandleFunc("GET /wechat/{$}", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; media-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.Write([]byte(privateWeChatHTML))
	}))
	mux.HandleFunc("POST /wechat/resolve", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != origin {
			http.Error(w, "Wrong origin", http.StatusForbidden)
			return
		}
		var x struct{ URL string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&x) != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效链接"})
			return
		}
		u := snapShareURL(reWeChat.FindString(x.URL))
		if u == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请粘贴微信视频号分享短链接"})
			return
		}
		p.resolve(w, r, u)
	}))
	mux.HandleFunc("GET /wechat/video.mp4", guard(p.serveVideo))
	return mux
}

func servePrivateWeChat() error {
	digest, err := hex.DecodeString(os.Getenv("VIDEO_SAVER_WECHAT_SHA256"))
	if err != nil || len(digest) != sha256.Size {
		return errors.New("missing private WeChat password hash")
	}
	origin := os.Getenv("VIDEO_SAVER_WECHAT_ORIGIN")
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid HTTPS origin")
	}
	dir, err := os.MkdirTemp("", "video-saver-wechat-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	p := &snapanyPrototype{dir: dir, privateOrigin: origin, mediaPath: "/wechat/video.mp4"}
	srv := http.Server{Addr: getenv("LISTEN_ADDR", "127.0.0.1:18766"), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 90 * time.Second, Handler: privateWeChatHandler(origin, digest, p)}
	return srv.ListenAndServe()
}

const privateWeChatHTML = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>微信视频号 · Video Saver</title>
<style>body{max-width:480px;margin:55px auto;padding:0 18px;font:17px system-ui}textarea,video{box-sizing:border-box;width:100%;margin:10px 0}button{width:100%;background:#d91a45;color:#fff;border:0;padding:12px;border-radius:8px;font:inherit}a:not([hidden]){display:block;margin-top:12px}</style>
<h2>微信视频号下载</h2><p>短链先交给 mtotech，失败后交给 SnapAny。请只下载你有权保存的内容。</p>
<textarea id="url" maxlength="2000" rows="3" placeholder="粘贴视频号分享链接"></textarea>
<button id="go">预览</button><div id="status" role="status"></div>
<video id="preview" controls playsinline preload="metadata" hidden></video>
<a id="download" href="/wechat/video.mp4" download="微信视频号.mp4" hidden>下载 MP4</a>
<script>
const q=s=>document.querySelector(s), status=q('#status'), box=q('#url'), go=q('#go'), view=q('#preview'), dl=q('#download');
go.onclick=async()=>{
 if(!box.value.trim())return;
 go.disabled=true;view.pause();view.removeAttribute('src');view.load();view.hidden=true;dl.hidden=true;status.textContent='正在解析…';
 try{const r=await fetch('/wechat/resolve',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({url:box.value})});const d=await r.json();
 if(!d.ok){status.textContent=d.error;return}
 view.src=d.videoUrl+'?v='+Date.now();dl.href=view.src;view.hidden=false;dl.hidden=false;status.textContent='可以预览并下载。';
 }catch{status.textContent='暂时没有完成解析，请稍后再试。'}finally{go.disabled=false}
};
</script></html>`
