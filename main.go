package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
)

var (
	reDouyin   = regexp.MustCompile(`https://v\.douyin\.com/[A-Za-z0-9_-]+/?`)
	reVideoURI = regexp.MustCompile(`"uri":"(v[^"]+)"`)
	host       string
)

func loadEnv(file string) {
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key, val := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func publicRelease() bool { return os.Getenv("VIDEO_SAVER_PUBLIC") == "1" }

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--snapany-private" {
		if err := servePrivateWeChat(); err != nil {
			log.Fatal(err)
		}
		return
	}
	loadEnv(".env")
	host = getenv("HOST", "http://localhost:8080")
	addr := getenv("LISTEN_ADDR", ":8080")
	if len(os.Args) == 2 && os.Args[1] == "--snapany-local" {
		if !loopbackAddr(addr) {
			log.Fatal("SnapAny prototype requires an explicit IPv4 loopback bind")
		}
		dir, err := os.MkdirTemp("", "video-saver-snapany-")
		if err != nil {
			log.Fatal(err)
		}
		snapanyLocal = &snapanyPrototype{addr: addr, dir: dir}
		http.HandleFunc("/local-snapany/video.mp4", snapanyLocal.serveVideo)
	}

	http.HandleFunc("/", home)
	if publicRelease() {
		http.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
		http.HandleFunc("GET /wechat/media/{id}", servePublicMedia)
	}
	http.HandleFunc("/api/resolve", apiResolve)
	http.HandleFunc("/play/", handlePlay)
	http.HandleFunc("/proxy", handleProxy)

	fmt.Println("Listening on", addr)
	if snapanyLocal != nil {
		if err := snapanyLocal.serve(); err != nil {
			log.Fatal(err)
		}
		return
	}
	var handler http.Handler = http.DefaultServeMux
	if os.Getenv("VIDEO_SAVER_SITE_AUTH") == "1" {
		auth, err := configuredSiteAuth()
		if err != nil {
			log.Fatal(err)
		}
		handler = auth.wrap(handler)
	}
	log.Fatal(http.ListenAndServe(addr, handler))
}

func home(w http.ResponseWriter, r *http.Request) {
	page := `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Video Saver</title>
  <style>
    body { font-family: sans-serif; max-width: 500px; margin: 60px auto; padding: 0 20px; }
    textarea { width: 100%; padding: 10px; font-size: 14px; border: 1px solid #ddd; border-radius: 8px; resize: vertical; box-sizing: border-box; }
    button { margin-top: 10px; width: 100%; padding: 12px; background: #fe2c55; color: white; border: none; border-radius: 8px; font-size: 16px; cursor: pointer; }
    button:disabled { opacity: 0.6; }
    #status a[aria-disabled="true"] { color: #3f5c46; text-decoration: none; cursor: default; }
    #status .download-retry { display: block; width: auto; margin-top: 8px; padding: 6px 10px; background: transparent; color: #265934; border: 1px solid #83a889; font-size: 14px; }
    #status .download-retry[hidden] { display: none; }
    video { width: 100%; margin-top: 16px; border-radius: 8px; display: none; }
    #status { margin-top: 12px; padding: 10px; border-radius: 8px; display: none; }
    .ok { background: #e8f5e9; color: #2e7d32; } .err { background: #fdecea; color: #c62828; }
  </style>
</head>
<body>
  <h2>视频提取（抖音 / 小红书 / 微信视频号 / 红果分享片段）</h2>
  <!-- local-snapany-note -->
  <textarea id="url" rows="4" placeholder="粘贴抖音 / 小红书 / 微信视频号 / 红果的分享链接..."></textarea>
  <button id="btn" onclick="resolve()">预览</button>
  <video id="player" controls preload="metadata"></video>
  <div id="status"></div>
  <script>
    async function resolve() {
      const url = document.getElementById('url').value.trim()
      if (!url) return
      const btn = document.getElementById('btn')
      btn.disabled = true
      btn.textContent = '解析中...'
      setStatus('', '')
      const player = document.getElementById('player')
      player.pause()
      player.removeAttribute('src')
      player.load()
      player.style.display = 'none'
      try {
        const res = await fetch('/api/resolve', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ url })
        })
        const data = await res.json()
        if (data.ok) {
          const videoUrl = new URL(data.videoUrl, location.href)
          if (videoUrl.origin !== location.origin) throw new Error('unexpected video origin')
          player.src = videoUrl.href
          player.style.display = 'block'
          const name = {hongguo: '红果分享片段', douyin: '抖音', xiaohongshu: '小红书', wechat: '微信视频号'}[data.platform] || '视频'
          setStatus('ok', '✓ ' + name + '解析成功 · ')
          const link = document.createElement('a')
          link.href = videoUrl.href
          link.download = name + '.mp4'
          link.textContent = '点击下载'
          const retry = document.createElement('button')
          retry.type = 'button'
          retry.className = 'download-retry'
          retry.textContent = '重新下载'
          retry.hidden = true
          let started = false
          link.addEventListener('click', event => {
            if (started) {
              event.preventDefault()
              return
            }
            started = true
            link.textContent = '已请求下载'
            link.setAttribute('aria-disabled', 'true')
            retry.hidden = false
          })
          retry.addEventListener('click', () => {
            started = false
            link.textContent = '点击下载'
            link.removeAttribute('aria-disabled')
            retry.hidden = true
            link.focus()
          })
          document.getElementById('status').append(link, retry)
          if (/iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)) {
            const hint = document.createElement('small')
            hint.textContent = 'iPhone：下载后在「文件」里打开，点分享 → 存储视频，即可存到相册。'
            hint.style.display = 'block'
            hint.style.marginTop = '8px'
            document.getElementById('status').appendChild(hint)
          }
        } else {
          setStatus('err', '✗ ' + data.error)
        }
      } catch (e) {
        setStatus('err', '✗ 网络错误')
      }
      btn.disabled = false
      btn.textContent = '预览'
    }
    function setStatus(cls, msg) {
      const s = document.getElementById('status')
      s.className = cls; s.textContent = msg; s.style.display = msg ? 'block' : 'none'
    }
  </script>
</body>
</html>`
	if snapanyLocal != nil && snapanyLocal.local(r) {
		page = strings.Replace(page, "<!-- local-snapany-note -->", "<p>本机试用：视频号短链会先交给 mtotech，失败后交给 SnapAny。请只下载你有权保存的视频。</p>", 1)
	} else if publicRelease() {
		page = strings.Replace(page, "<!-- local-snapany-note -->", "<p>视频号短链会交给 mtotech 解析，下载链接有效期最多 10 分钟。请只下载有权保存的内容。</p>", 1)
	} else if publicRelease() {
		page = strings.Replace(page, "<body>", `<body data-wechat-external="yes">`, 1)
		page = strings.Replace(page, "<!-- local-snapany-note -->", "<p>抖音和小红书站内下载。微信视频号会打开 SnapAny 网页。</p>", 1)
	}
	w.Write([]byte(page))
}

// apiResolve extracts the video URI and returns a playable URL.
func apiResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method_not_allowed"})
		return
	}

	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid_request"})
		return
	}
	if snapanyLocal != nil {
		if u := snapShareURL(reWeChat.FindString(body.URL)); u != "" {
			snapanyLocal.resolve(w, r, u)
			return
		}
	}

	if publicRelease() && reWeChat.MatchString(body.URL) && !reDouyin.MatchString(body.URL) && !reXHS.MatchString(body.URL) {
		resolvePublicWeChat(w, r, snapShareURL(reWeChat.FindString(body.URL)))
		return
	}
	path, platform, err := resolveAny(body.URL)
	if err != nil {
		log.Printf("resolve error: %v", err)
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	videoURL := host + path
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "videoUrl": videoURL, "platform": platform})
}

// handlePlay proxies the video stream from Douyin CDN.
func handlePlay(w http.ResponseWriter, r *http.Request) {
	uri := strings.TrimPrefix(r.URL.Path, "/play/")
	if uri == "" {
		http.Error(w, "missing uri", http.StatusBadRequest)
		return
	}

	upstream := "https://aweme.snssdk.com/aweme/v1/play/?video_id=" + uri + "&ratio=1080p&line=0"

	req, err := http.NewRequest("GET", upstream, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 16_0 like Mac OS X) AppleWebKit/605.1.15")
	req.Header.Set("Referer", "https://www.douyin.com/")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	io.Copy(w, resp.Body)
}

func extractVideoURI(shareURL string) (string, error) {
	req, err := http.NewRequest("GET", shareURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 16_0 like Mac OS X) AppleWebKit/605.1.15")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	match := reVideoURI.FindSubmatch(body)
	if len(match) < 2 {
		return "", fmt.Errorf("video URI not found in page")
	}
	return string(match[1]), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
