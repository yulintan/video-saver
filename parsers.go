package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"video-saver/hongguo"
)

// --- Platform detection ---

var (
	reXHS    = regexp.MustCompile(`https?://(?:www\.)?(?:xiaohongshu\.com|xhslink\.com)/[^\s"'<>]+`)
	reWeChat = regexp.MustCompile(`https?://(?:channels\.weixin\.qq\.com|finder\.video\.qq\.com|mp\.weixin\.qq\.com|weixin\.qq\.com/sph)/[^\s"'<>]+`)
)

// resolveAny detects the platform from the pasted text and returns a
// playable proxy URL path (relative), or an error.
func resolveAny(text string) (string, string, error) {
	if m := hongguo.Share.FindString(text); m != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		clip, err := hongguo.Resolve(ctx, http.DefaultClient, m)
		if err != nil {
			return "", "hongguo", err
		}
		return "/proxy?u=" + base64.RawURLEncoding.EncodeToString([]byte(clip)) + "&ref=hongguo", "hongguo", nil
	}
	if m := reDouyin.FindString(text); m != "" {
		uri, err := extractVideoURI(m)
		if err != nil {
			return "", "douyin", err
		}
		return "/play/" + uri, "douyin", nil
	}
	if m := reXHS.FindString(text); m != "" {
		videoURL, err := extractXHSVideo(m)
		if err != nil {
			return "", "xiaohongshu", err
		}
		videoURL = normalizeXHSMedia(videoURL)
		if videoURL == "" {
			return "", "xiaohongshu", fmt.Errorf("小红书返回了不支持的视频地址")
		}
		return "/proxy?u=" + base64.RawURLEncoding.EncodeToString([]byte(videoURL)) + "&ref=xhs", "xiaohongshu", nil
	}
	if m := reWeChat.FindString(text); m != "" {
		videoURL, err := extractWeChatVideo(m)
		if err != nil {
			return "", "wechat", err
		}
		return "/proxy?u=" + base64.RawURLEncoding.EncodeToString([]byte(videoURL)) + "&ref=wechat", "wechat", nil
	}
	return "", "", fmt.Errorf("no supported URL found (douyin / xiaohongshu / wechat channels / hongguo)")
}

func fetchPage(pageURL, ua string) ([]byte, string, error) {
	req, err := http.NewRequest("GET", pageURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("小红书页面 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return body, resp.Request.URL.String(), err
}

const mobileUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"

// --- Xiaohongshu ---
// Share page HTML embeds window.__INITIAL_STATE__ JSON. The note's
// video.media.stream.h264[].masterUrl is a direct MP4; originVideoKey
// maps to https://sns-video-bd.xhscdn.com/{key}.

var (
	reXHSMaster = regexp.MustCompile(`"masterUrl"\s*:\s*"(https:[^"]+?\.mp4[^"]*)"`)
	reXHSOrigin = regexp.MustCompile(`"originVideoKey"\s*:\s*"([^"]+)"`)
	reXHSState  = regexp.MustCompile(`(?s)window\.__INITIAL_STATE__\s*=\s*(\{.*?\})\s*;?\s*</script>`)
)

func extractXHSVideo(shareURL string) (string, error) {
	body, finalURL, err := fetchPage(shareURL, mobileUA)
	if err != nil {
		return "", err
	}
	page, _ := url.Parse(finalURL)
	if page != nil && (strings.HasPrefix(page.Path, "/404/sec_") || strings.HasPrefix(page.Path, "/website-login/")) {
		return "", fmt.Errorf("小红书跳转至安全验证或登录页，未取得笔记内容")
	}
	return parseXHSVideoHTML(string(body))
}

func parseXHSVideoHTML(html string) (string, error) {
	// Strategy 1: parse __INITIAL_STATE__ JSON properly.
	if m := reXHSState.FindStringSubmatch(html); len(m) == 2 {
		raw := strings.ReplaceAll(m[1], "undefined", "null")
		var state any
		if json.Unmarshal([]byte(raw), &state) == nil {
			if note := xhsPrimaryNote(state); note != nil {
				if note["type"] == "normal" && note["video"] == nil {
					return "", fmt.Errorf("这条小红书笔记是图文，没有视频。请粘贴视频笔记的分享链接")
				}
				// 不从推荐笔记里挑视频，避免下载到另一条内容。
				state = note
				master := findXHSStreamURL(state)
				if master != "" {
					return master, nil
				}
				scoped, err := json.Marshal(note)
				if err != nil {
					return "", fmt.Errorf("无法读取这条小红书笔记")
				}
				html = string(scoped)
			}
			if u := findXHSStreamURL(state); u != "" {
				return u, nil
			}
		}
	}
	// Strategy 2: regex masterUrl.
	if m := reXHSMaster.FindStringSubmatch(html); len(m) == 2 {
		return unescapeJSONURL(m[1]), nil
	}
	// Strategy 3: originVideoKey -> CDN URL.
	if m := reXHSOrigin.FindStringSubmatch(html); len(m) == 2 {
		return "https://sns-video-bd.xhscdn.com/" + unescapeJSONURL(m[1]), nil
	}
	return "", fmt.Errorf("没找到小红书视频。请确认分享的是可以公开播放的视频笔记")
}

// Mobile share pages place the primary note in noteData.data.noteData.
func xhsPrimaryNote(state any) map[string]any {
	for _, key := range []string{"noteData", "data", "noteData"} {
		obj, ok := state.(map[string]any)
		if !ok {
			return nil
		}
		state = obj[key]
	}
	note, _ := state.(map[string]any)
	return note
}

// findXHSStreamURL walks decoded JSON looking for stream.h264 masterUrl,
// preferring the highest height entry when present.
func findXHSStreamURL(v any) string {
	best, bestH := "", -1
	var walk func(any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if mu, ok := n["masterUrl"].(string); ok && strings.Contains(mu, ".mp4") {
				h := 0
				if hv, ok := n["height"].(float64); ok {
					h = int(hv)
				}
				if h > bestH {
					best, bestH = mu, h
				}
			}
			for _, c := range n {
				walk(c)
			}
		case []any:
			for _, c := range n {
				walk(c)
			}
		}
	}
	walk(v)
	return best
}

// --- WeChat Channels (视频号) ---
// Two-step via Tencent Yuanbao: sph link -> get_parse_result (needs
// YUANBAO_COOKIE) -> token+eid -> get_feed_info -> h264VideoInfo.videoUrl.
// Personal use only: high-frequency calls risk the Yuanbao account.

func extractWeChatVideo(shareURL string) (string, error) {
	cookie := getenv("YUANBAO_COOKIE", "")
	if cookie == "" {
		return "", fmt.Errorf("YUANBAO_COOKIE not set (login at yuanbao.tencent.com, copy Cookie header)")
	}
	// Step 1: Yuanbao parse.
	payload, _ := json.Marshal(map[string]any{
		"type":  "video_channel_url",
		"url":   shareURL,
		"scene": 1,
	})
	req, err := http.NewRequest("POST", "https://yuanbao.tencent.com/api/weixin/get_parse_result", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", mobileUA)
	req.Header.Set("Referer", "https://yuanbao.tencent.com/")
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return "", fmt.Errorf("元宝拒绝了本服务的请求 (HTTP 401)。浏览器登录不会更新本服务的凭据；请检查本机配置，更新后重启服务再试")
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("元宝解析 HTTP %d", resp.StatusCode)
	}
	var parseResp struct {
		Data struct {
			PlayableURL string `json:"playable_url"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parseResp); err != nil {
		return "", fmt.Errorf("yuanbao parse decode: %w", err)
	}
	u, err := url.Parse(parseResp.Data.PlayableURL)
	if err != nil {
		return "", fmt.Errorf("元宝 playable_url 格式错误")
	}
	token, eid := u.Query().Get("token"), u.Query().Get("eid")
	if token == "" || eid == "" {
		return "", fmt.Errorf("元宝 playable_url 缺少 token 或 eid")
	}
	// Step 2: feed info.
	feedPayload, _ := json.Marshal(map[string]any{
		"baseReq":  map[string]any{"generalToken": token},
		"exportId": eid,
	})
	req2, err := http.NewRequest("POST", "https://channels.weixin.qq.com/finder-preview/api/feed/get_feed_info", bytes.NewReader(feedPayload))
	if err != nil {
		return "", err
	}
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Origin", "https://channels.weixin.qq.com")
	req2.Header.Set("Referer", "https://channels.weixin.qq.com/")
	req2.Header.Set("User-Agent", mobileUA)
	resp2, err := client.Do(req2)
	if err != nil {
		return "", err
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != 200 {
		return "", fmt.Errorf("视频号接口 HTTP %d", resp2.StatusCode)
	}
	var feedResp struct {
		Data struct {
			FeedInfo struct {
				H264VideoInfo struct {
					VideoURL string `json:"videoUrl"`
				} `json:"h264VideoInfo"`
			} `json:"feedInfo"`
		} `json:"data"`
		ErrMsg string `json:"errMsg"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&feedResp); err != nil {
		return "", fmt.Errorf("feed info decode: %w", err)
	}
	videoURL := feedResp.Data.FeedInfo.H264VideoInfo.VideoURL
	if videoURL == "" {
		return "", fmt.Errorf("feed info returned no videoUrl: %s", feedResp.ErrMsg)
	}
	return videoURL, nil
}

func unescapeJSONURL(s string) string {
	var decoded string
	if err := json.Unmarshal([]byte(`"`+s+`"`), &decoded); err == nil {
		return strings.ReplaceAll(decoded, "&amp;", "&")
	}
	r := strings.NewReplacer(`\/`, "/", `\u0026`, "&", `\u003d`, "=", "&amp;", "&")
	return r.Replace(s)
}

var redNoteVideoHost = regexp.MustCompile(`^sns-v[0-9]+\.rednotecdn\.com$`)

func normalizeXHSMedia(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	// On mobile share pages RedNote can publish an HTTP CDN URL.
	// Use its HTTPS equivalent so transfers never downgrade to plaintext.
	if u.Scheme == "http" {
		u.Scheme = "https"
	}
	if !allowedXHSMedia(u) {
		return ""
	}
	return u.String()
}

func allowedXHSMedia(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".xhscdn.com") || redNoteVideoHost.MatchString(h)
}

var xhsMediaClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 || !allowedXHSMedia(req.URL) {
			return fmt.Errorf("小红书媒体重定向已阻止")
		}
		return nil
	},
}

// --- Generic proxy for XHS / WeChat CDN URLs ---

func handleProxy(w http.ResponseWriter, r *http.Request) {
	enc := r.URL.Query().Get("u")
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(raw) == 0 {
		http.Error(w, "bad u", http.StatusBadRequest)
		return
	}
	upstream := string(raw)
	u, err := url.Parse(upstream)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		http.Error(w, "bad upstream", http.StatusBadRequest)
		return
	}
	// Only proxy known video CDNs to avoid becoming an open proxy.
	hostOK := false
	for _, suffix := range []string{".xhscdn.com", ".qq.com", ".gtimg.com", ".weixin.qq.com"} {
		if strings.HasSuffix(u.Host, suffix) {
			hostOK = true
		}
	}
	isXHS := r.URL.Query().Get("ref") == "xhs"
	if isXHS {
		hostOK = allowedXHSMedia(u)
	}
	isHG := r.URL.Query().Get("ref") == "hongguo"
	if isHG {
		hostOK = hongguo.Allowed(u)
	} else if publicRelease() && !isXHS {
		hostOK = false
	}
	if !hostOK {
		http.Error(w, "upstream host not allowed", http.StatusForbidden)
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), "GET", upstream, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("User-Agent", mobileUA)
	switch r.URL.Query().Get("ref") {
	case "xhs":
		req.Header.Set("Referer", "https://www.xiaohongshu.com/")
	case "wechat":
		req.Header.Set("Referer", "https://channels.weixin.qq.com/")
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}

	client := http.DefaultClient
	if isXHS {
		client = xhsMediaClient
	}
	if isHG {
		client = &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "video source unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if publicRelease() {
		ct := strings.ToLower(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0])
		if (resp.StatusCode != 200 && resp.StatusCode != 206) || (ct != "video/mp4" && ct != "application/octet-stream") {
			http.Error(w, "视频源不可用", http.StatusBadGateway)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "video/mp4")
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}
