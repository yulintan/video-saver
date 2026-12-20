package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
https://youtu.be/abc123|https://vm.tiktok.com/abc123/)
  case " $* " in *' --merge-output-format mp4 '*' -o video.%(ext)s '*) ;; *) exit 2;; esac
  printf '0000ftypisomtest' > video.mp4;;
*) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ffmpeg", "ffprobe", "deno"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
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
			entries, err := os.ReadDir(dest)
			if err != nil || len(entries) != 1 {
				t.Fatalf("unexpected files after download: %v %v", entries, err)
			}
		}
	}
}

func TestDownloaderArguments(t *testing.T) {
	tools := downloadTools{ytDLP: "/tools/yt-dlp", ffmpeg: "/tools/ffmpeg", deno: "/tools/deno"}
	for _, platform := range []string{"youtube", "tiktok"} {
		args := tools.args("https://example.invalid/video", platform)
		hasDeno := false
		for i, arg := range args {
			if arg == "--js-runtimes" && args[i+1] == "deno:"+tools.deno {
				hasDeno = true
			}
		}
		if hasDeno != (platform == "youtube") || args[len(args)-2] != "--" || !strings.Contains(mp4Format, "+ba") {
			t.Fatalf("incorrect options: %v", args)
		}
	}
}

func TestFindDependency(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "folder with spaces")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	want := filepath.Join(dir, name)
	if err := os.WriteFile(want, nil, 0700); err != nil {
		t.Fatal(err)
	}
	if got := findDependency("yt-dlp", []string{".", "", dir}); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLocalDownloadFailuresLeaveNoFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	for label, action := range map[string]string{
		"partial": "printf '0000ftypisomtest' > video.mp4; exit 1",
		"invalid": "printf 'not video at all' > video.mp4",
		"skipped": "exit 0",
	} {
		t.Run(label, func(t *testing.T) {
			dest := t.TempDir()
			fake := filepath.Join(t.TempDir(), "yt-dlp")
			if err := os.WriteFile(fake, []byte("#!/bin/sh\n"+action+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			tools := downloadTools{ytDLP: fake, ffmpeg: "/tools/ffmpeg", ffprobe: "/tools/ffprobe", deno: "/tools/deno"}
			if _, err := downloadWithTools(context.Background(), tools, "https://youtu.be/abc", dest, filepath.Join(dest, "out.mp4"), "youtube"); err == nil {
				t.Fatal("failed download reported success")
			}
			files, err := os.ReadDir(dest)
			if err != nil || len(files) != 0 {
				t.Fatalf("download left files: %v %v", files, err)
			}
		})
	}
}

// Opt-in because CI does not need to install third-party media tools. No
// external video is fetched: exercise DASH selection and the real merge locally.
func TestRealDASHMerge(t *testing.T) {
	if os.Getenv("VIDEO_SAVER_TEST_MEDIA") != "1" {
		t.Skip("set VIDEO_SAVER_TEST_MEDIA=1 to test with installed tools")
	}
	tools := discoverTools()
	if tools.ffmpeg == "" || tools.ffprobe == "" || tools.ytDLP == "" {
		t.Fatal("ffmpeg, ffprobe and yt-dlp are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	media := t.TempDir()
	makeFixture := exec.CommandContext(ctx, tools.ffmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=blue:s=1280x720:r=24",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", "2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-f", "dash", "-adaptation_sets", "id=0,streams=v id=1,streams=a",
		filepath.Join(media, "fixture.mpd"))
	if log, err := makeFixture.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, log)
	}
	handler := http.FileServer(http.Dir(media))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".mpd") {
			w.Header().Set("Content-Type", "application/dash+xml")
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	dest := t.TempDir()
	out, err := downloadWithTools(ctx, tools, server.URL+"/fixture.mpd", dest, filepath.Join(dest, "merged.mp4"), "tiktok")
	if err != nil {
		t.Fatal(err)
	}
	probe := exec.CommandContext(ctx, tools.ffprobe, "-v", "error",
		"-show_entries", "stream=codec_type,height", "-of", "json", out.FilePath)
	log, err := probe.Output()
	if err != nil || !bytes.Contains(log, []byte(`"audio"`)) || !bytes.Contains(log, []byte(`"height": 720`)) {
		t.Fatalf("missing expected tracks or resolution: %v %s", err, log)
	}
}
