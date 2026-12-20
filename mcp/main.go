package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var sharePatterns = []*regexp.Regexp{
	regexp.MustCompile(`https://v\.douyin\.com/[a-zA-Z0-9_-]+/?`),
	regexp.MustCompile(`https?://(?:www\.)?(?:xhslink\.com|xiaohongshu\.com)/[^\s"'<>()，。；、]+`),
	regexp.MustCompile(`https://weixin\.qq\.com/sph/[a-zA-Z0-9]+/?`),
}

type input struct {
	ShareURL string `json:"share_url" jsonschema:"A supported video share link, or share text containing it."`
}

type output struct {
	Platform     string `json:"platform" jsonschema:"douyin, xiaohongshu, or wechat"`
	DownloadURL  string `json:"download_url" jsonschema:"URL on the configured Video Saver, for immediate download."`
	ExpiresInSec int    `json:"expires_in_seconds,omitempty" jsonschema:"Maximum lifetime for temporary links when known."`
}

type bridge struct {
	api, site *url.URL
	client    *http.Client
	mu        sync.Mutex
	tokens    float64
	last      time.Time
	inFlight  chan struct{}
}

func newBridge(api, site string) (*bridge, error) {
	a, ae := url.Parse(api)
	s, se := url.Parse(site)
	isOrigin := func(u *url.URL) bool {
		return u != nil && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
	}
	if ae != nil || se != nil || !isOrigin(a) || !isOrigin(s) || (a.Scheme != "http" && a.Scheme != "https") || !secureOrLoopback(a) || !secureOrLoopback(s) {
		return nil, errors.New("invalid Video Saver backend or public origin")
	}
	return &bridge{
		api: a, site: s, tokens: 5, last: time.Now(), inFlight: make(chan struct{}, 2),
		client: &http.Client{
			Timeout:       3 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func secureOrLoopback(u *url.URL) bool {
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"))
}

func (b *bridge) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tokens = min(5.0, b.tokens+max(0, now.Sub(b.last).Seconds())/3)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

var localLinks = []*regexp.Regexp{
	regexp.MustCompile(`https://(?:(?:www\.|m\.)?youtube\.com/(?:watch\?[^\s"'<>()，。；、]+|shorts/[A-Za-z0-9_-]+)|youtu\.be/[A-Za-z0-9_-]+)`),
	regexp.MustCompile(`https://(?:(?:www\.|m\.)?tiktok\.com/(?:@[\w.-]+/video/[0-9]+|t/[A-Za-z0-9]+/?)|(?:vm|vt)\.tiktok\.com/[A-Za-z0-9]+/?)`),
}

func localPlatform(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch u.Hostname() {
	case "www.youtube.com", "youtube.com", "m.youtube.com", "youtu.be":
		return "youtube"
	case "www.tiktok.com", "m.tiktok.com", "tiktok.com", "vm.tiktok.com", "vt.tiktok.com":
		return "tiktok"
	}
	return ""
}

func normalizedShare(s string) string {
	if len(s) > 4096 {
		return ""
	}
	for _, re := range append(localLinks, sharePatterns...) {
		if raw := re.FindString(s); raw != "" {
			u, e := url.Parse(strings.TrimRight(raw, ".,;!"))
			if e != nil || u.Host == "" || u.User != nil {
				continue
			}
			u.Scheme = "https"
			u.Fragment = ""
			return u.String()
		}
	}
	return ""
}

func (b *bridge) resolve(ctx context.Context, raw string) (output, error) {
	u := normalizedShare(raw)
	if localPlatform(u) != "" {
		return output{}, errors.New("Use download_video for YouTube and TikTok links.")
	}
	if u == "" {
		return output{}, errors.New("Use a Douyin, Xiaohongshu, or WeChat Channels video share link.")
	}
	select {
	case b.inFlight <- struct{}{}:
		defer func() { <-b.inFlight }()
	default:
		return output{}, errors.New("Video Saver is busy. Try again in a few seconds.")
	}
	if !b.allow(time.Now()) {
		return output{}, errors.New("Video Saver MCP rate limit reached. Try again in a few seconds.")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"url": u})
	req, e := http.NewRequestWithContext(ctx, "POST", b.api.ResolveReference(&url.URL{Path: "/api/resolve"}).String(), bytes.NewReader(body))
	if e != nil {
		return output{}, errors.New("Cannot prepare the request to Video Saver.")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, e := b.client.Do(req)
	if e != nil {
		return output{}, errors.New("Video Saver is temporarily unreachable.")
	}
	defer res.Body.Close()
	var result struct {
		OK       bool   `json:"ok"`
		Platform string `json:"platform"`
		VideoURL string `json:"videoUrl"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 16384)).Decode(&result) != nil || !result.OK {
		return output{}, errors.New("Video Saver could not resolve this link. Check that it is public and contains a playable video.")
	}
	pathPrefix := map[string]string{"douyin": "/play/", "xiaohongshu": "/proxy", "wechat": "/wechat/media/"}[result.Platform]
	media, e := url.Parse(result.VideoURL)
	if e != nil || pathPrefix == "" || media.User != nil || media.Fragment != "" {
		return output{}, errors.New("Video Saver did not return a valid download URL.")
	}
	media = b.site.ResolveReference(media)
	if media.Scheme != b.site.Scheme || media.Host != b.site.Host || !strings.HasPrefix(media.EscapedPath(), pathPrefix) || (result.Platform == "xiaohongshu" && media.Path != pathPrefix) {
		return output{}, errors.New("Video Saver did not return a valid download URL.")
	}
	out := output{Platform: result.Platform, DownloadURL: media.String()}
	if result.Platform == "wechat" {
		out.ExpiresInSec = 600
	}
	return out, nil
}

const maxDownload = int64(512 << 20)

type savedVideo struct {
	Platform string `json:"platform"`
	FilePath string `json:"file_path"`
	Bytes    int64  `json:"bytes"`
	Reused   bool   `json:"reused"`
}

func (b *bridge) download(ctx context.Context, share, dest string) (savedVideo, error) {
	raw := normalizedShare(share)
	platform := localPlatform(raw)
	var result output
	if platform == "" {
		var err error
		result, err = b.resolve(ctx, share)
		if err != nil {
			return savedVideo{}, err
		}
		platform = result.Platform
	}
	if err := os.MkdirAll(dest, 0700); err != nil {
		return savedVideo{}, fmt.Errorf("cannot create the configured download directory: %w", err)
	}
	digest := sha256.Sum256([]byte(raw))
	path := filepath.Join(dest, platform+"-"+hex.EncodeToString(digest[:6])+".mp4")
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() || st.Size() < 12 {
			return savedVideo{}, errors.New("download destination already exists and is not a usable file")
		}
		return savedVideo{Platform: platform, FilePath: path, Bytes: st.Size(), Reused: true}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return savedVideo{}, err
	}
	if platform == "youtube" || platform == "tiktok" {
		select {
		case b.inFlight <- struct{}{}:
			defer func() { <-b.inFlight }()
		default:
			return savedVideo{}, errors.New("Video Saver is busy. Try again shortly.")
		}
		if !b.allow(time.Now()) {
			return savedVideo{}, errors.New("Video Saver rate limit reached")
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "yt-dlp", "--ignore-config", "--no-playlist", "--match-filter", "!is_live", "-f", "best[ext=mp4][protocol=https]", "-o", "-", "--", raw)
		stream, err := cmd.StdoutPipe()
		if err != nil {
			return savedVideo{}, err
		}
		if err := cmd.Start(); err != nil {
			return savedVideo{}, fmt.Errorf("cannot start yt-dlp; install it on the MCP server PATH: %w", err)
		}
		out, saveErr := saveMP4(stream, -1, dest, path, platform, cmd.Wait)
		if saveErr != nil {
			cancel()
			stream.Close()
			cmd.Wait()
		}
		return out, saveErr
	}
	req, err := http.NewRequestWithContext(ctx, "GET", result.DownloadURL, nil)
	if err != nil {
		return savedVideo{}, errors.New("invalid download location")
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return savedVideo{}, errors.New("video download failed or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxDownload {
		return savedVideo{}, errors.New("video is unavailable or exceeds the 512 MiB download limit")
	}
	return saveMP4(resp.Body, resp.ContentLength, dest, path, platform, nil)
}

func saveMP4(stream io.Reader, length int64, dest, path, platform string, finish func() error) (savedVideo, error) {
	header := make([]byte, 12)
	if _, err := io.ReadFull(stream, header); err != nil || string(header[4:8]) != "ftyp" {
		return savedVideo{}, errors.New("the download did not return an MP4 file")
	}
	f, err := os.CreateTemp(dest, ".video-saver-*.part")
	if err != nil {
		return savedVideo{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(header); err != nil {
		return savedVideo{}, err
	}
	n, err := io.Copy(f, io.LimitReader(stream, maxDownload-int64(len(header))+1))
	size := n + int64(len(header))
	if err != nil || size > maxDownload || (length >= 0 && length != size) {
		return savedVideo{}, errors.New("incomplete video or download limit exceeded")
	}
	if finish != nil {
		if err := finish(); err != nil {
			return savedVideo{}, fmt.Errorf("downloader failed: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		return savedVideo{}, err
	}
	if err := os.Link(f.Name(), path); err != nil {
		if st, e := os.Lstat(path); errors.Is(err, os.ErrExist) && e == nil && st.Mode().IsRegular() && st.Size() >= 12 {
			return savedVideo{Platform: platform, FilePath: path, Bytes: st.Size(), Reused: true}, nil
		}
		return savedVideo{}, err
	}
	return savedVideo{Platform: platform, FilePath: path, Bytes: size}, nil
}

func (b *bridge) server(dest string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "video-saver", Version: "1.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "resolve_video",
		Description: "Return a downloadable MP4 URL from a Douyin, Xiaohongshu or WeChat Channels share link. Use only for videos the user is authorized to save. This tool does not store a file.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, output, error) {
		out, err := b.resolve(ctx, in.ShareURL)
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "download_video",
		Description: "Download an authorized video from a YouTube, TikTok, Douyin, Xiaohongshu or WeChat Channels share link to the configured local Downloads directory. Maximum 512 MiB. Existing files are never overwritten.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, savedVideo, error) {
		out, err := b.download(ctx, in.ShareURL, dest)
		return nil, out, err
	})
	return server
}

func main() {
	api := os.Getenv("VIDEO_SAVER_MCP_BACKEND")
	if api == "" {
		api = "https://video-saver.yulin.ca"
	}
	site := os.Getenv("VIDEO_SAVER_PUBLIC_ORIGIN")
	if site == "" {
		site = api
	}
	dest := os.Getenv("VIDEO_SAVER_MCP_DOWNLOAD_DIR")
	if dest == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal(err)
		}
		dest = filepath.Join(home, "Downloads", "video-saver")
	}
	dest, err := filepath.Abs(dest)
	if err != nil {
		log.Fatal(err)
	}
	b, err := newBridge(api, site)
	if err != nil {
		log.Fatal(err)
	}
	if err := b.server(dest).Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
