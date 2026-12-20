package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPResolveAndDownload(t *testing.T) {
	video := []byte{0, 0, 0, 16, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 0, 0}
	var backend *httptest.Server
	var gets atomic.Int32
	backend = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/resolve":
			var in map[string]string
			if json.NewDecoder(r.Body).Decode(&in) != nil || in["url"] != "https://v.douyin.com/Wi_R3T_yH0o/" {
				t.Errorf("unexpected resolver input %v", in)
			}
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": "douyin", "videoUrl": backend.URL + "/play/test"})
		case "/play/test":
			gets.Add(1)
			w.Header().Set("Content-Type", "video/mp4")
			w.Write(video)
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	b, err := newBridge(backend.URL, backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	transportA, transportB := mcp.NewInMemoryTransports()
	ss, err := b.server(t.TempDir()).Connect(ctx, transportA, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil).Connect(ctx, transportB, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("unexpected tools: %v %v", tools, err)
	}
	args := map[string]any{"share_url": "复制打开抖音 https://v.douyin.com/Wi_R3T_yH0o/"}
	out, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "resolve_video", Arguments: args})
	if err != nil || out.IsError {
		t.Fatalf("could not resolve: %v %v", out, err)
	}
	for i := range 2 {
		out, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "download_video", Arguments: args})
		if err != nil || out.IsError {
			t.Fatalf("could not download: %v %v", out, err)
		}
		var d savedVideo
		data, _ := json.Marshal(out.StructuredContent)
		if json.Unmarshal(data, &d) != nil || d.Reused != (i == 1) || d.Bytes != int64(len(video)) {
			t.Fatalf("bad result: %v", d)
		}
		got, err := os.ReadFile(d.FilePath)
		if err != nil || !bytes.Equal(got, video) {
			t.Fatalf("saved bytes did not match")
		}
	}
	if gets.Load() != 1 {
		t.Fatalf("expected one transfer, got %d", gets.Load())
	}
}

func TestMCPInputAndOrigin(t *testing.T) {
	for _, v := range []string{"https://example.org/movie", "https://weixin.qq.com.evil.test/sph/abc"} {
		if got := normalizedShare(v); got != "" {
			t.Errorf("accepted %q", v)
		}
	}
	if _, err := newBridge("http://192.0.2.1", "https://example.org"); err == nil {
		t.Fatal("accepted insecure remote backend")
	}
}

func TestPlatformDownloads(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	bin := t.TempDir()
	script := `#!/bin/sh
for arg do last=$arg; done
case "$last" in
https://youtu.be/abc123|https://vm.tiktok.com/abc123/) printf '0000ftypisomtest';;
*) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	b, err := newBridge("https://example.invalid", "https://example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	for platform, raw := range map[string]string{"youtube": "分享 https://youtu.be/abc123", "tiktok": "分享 https://vm.tiktok.com/abc123/"} {
		dest := t.TempDir()
		for i := range 2 {
			got, err := b.download(context.Background(), raw, dest)
			if err != nil || got.Platform != platform || got.Bytes != 16 || got.Reused != (i == 1) {
				t.Fatalf("%s: %+v %v", platform, got, err)
			}
		}
	}
}
