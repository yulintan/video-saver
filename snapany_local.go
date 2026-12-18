package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

var snapanyLocal *snapanyPrototype
var sphPath = regexp.MustCompile(`^/sph/[A-Za-z0-9]+/?$`)

type snapanyPrototype struct {
	addr, dir                string
	privateOrigin, mediaPath string
	busy                     atomic.Bool
}

func (s *snapanyPrototype) serve() error {
	defer os.RemoveAll(s.dir)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{
		Addr: s.addr, ReadHeaderTimeout: 5 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(deadline)
	}()
	err := srv.ListenAndServe()
	stop()
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func snapShareURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "weixin.qq.com" || u.Scheme != "https" || u.User != nil || !sphPath.MatchString(u.Path) {
		return ""
	}
	return "https://weixin.qq.com" + u.Path
}

func loopbackAddr(addr string) bool {
	h, _, err := net.SplitHostPort(addr)
	return err == nil && h == "127.0.0.1"
}

func (s *snapanyPrototype) local(r *http.Request) bool {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && h == "127.0.0.1" && r.Host == s.addr &&
		r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == ""
}

func (s *snapanyPrototype) resolve(w http.ResponseWriter, r *http.Request, shareURL string) {
	origin := s.privateOrigin
	if origin == "" {
		origin = "http://" + s.addr
	}
	if (s.privateOrigin == "" && !s.local(r)) || r.Header.Get("Origin") != origin {
		http.Error(w, "Local browser only", http.StatusForbidden)
		return
	}
	if !s.busy.CompareAndSwap(false, true) {
		writeJSON(w, 429, map[string]any{"ok": false, "error": "已有一条视频正在处理"})
		return
	}
	defer s.busy.Store(false)
	f, err := os.CreateTemp(s.dir, "incoming-*.mp4")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "无法创建本机临时文件"})
		return
	}
	tmp := f.Name()
	f.Close()
	defer os.Remove(tmp)
	provider := "mtotech"
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	err = downloadMtotech(ctx, shareURL, tmp)
	cancel()
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		provider = "snapany"
		if err = s.downloadSnapAny(r.Context(), shareURL, tmp); err != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	if os.Rename(tmp, filepath.Join(s.dir, "video.mp4")) != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "无法保存视频"})
		return
	}
	path := s.mediaPath
	if path == "" {
		path = "/local-snapany/video.mp4"
	}
	writeJSON(w, 200, map[string]any{"ok": true, "videoUrl": path, "platform": "wechat", "provider": provider})
}

func (s *snapanyPrototype) serveVideo(w http.ResponseWriter, r *http.Request) {
	if (s.privateOrigin == "" && !s.local(r)) || (r.Method != "GET" && r.Method != "HEAD") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeFile(w, r, filepath.Join(s.dir, "video.mp4"))
}

func (s *snapanyPrototype) downloadSnapAny(parent context.Context, shareURL, tmp string) error {
	payload, _ := json.Marshal(map[string]string{"url": shareURL, "file": tmp})
	ctx, cancel := context.WithTimeout(parent, 55*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "local-snapany/download.cjs")
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "TMPDIR=" + s.dir, "VIDEO_SAVER_CHROMIUM_CHANNEL=" + os.Getenv("VIDEO_SAVER_CHROMIUM_CHANNEL"), "PLAYWRIGHT_BROWSERS_PATH=" + os.Getenv("PLAYWRIGHT_BROWSERS_PATH")}
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic

	if err := cmd.Run(); err != nil {
		if strings.TrimSpace(diagnostic.String()) == "blocked" || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("mtotech 未成功，SnapAny 要求验证或处理超时")
		}
		return errors.New("mtotech 和 SnapAny 均未完成下载")
	}
	return nil
}
