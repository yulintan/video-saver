package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Absolute directories only: desktop MCP clients often strip the login-shell
// PATH, and a workspace must not be able to shadow an installed dependency.
func dependencyDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, ".deno", "bin"))
	}
	switch runtime.GOOS {
	case "darwin":
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin")
	case "linux":
		dirs = append(dirs, "/home/linuxbrew/.linuxbrew/bin", "/usr/local/bin", "/usr/bin")
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(local) {
			dirs = append(dirs, filepath.Join(local, "Microsoft", "WinGet", "Links"))
			// Some WinGet recipes do not create a link for every dependency.
			for _, pkg := range []string{"Gyan.FFmpeg_*", "DenoLand.Deno_*", "yt-dlp.yt-dlp_*"} {
				matches, _ := filepath.Glob(filepath.Join(local, "Microsoft", "WinGet", "Packages", pkg))
				for _, dir := range matches {
					dirs = append(dirs, dir, filepath.Join(dir, "bin"))
					subdirs, _ := filepath.Glob(filepath.Join(dir, "ffmpeg-*", "bin"))
					dirs = append(dirs, subdirs...)
				}
			}
		}
	}
	return dirs
}

func findDependency(name string, dirs []string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name)
		st, err := os.Stat(path)
		if err == nil && st.Mode().IsRegular() && (runtime.GOOS == "windows" || st.Mode().Perm()&0111 != 0) {
			return path
		}
	}
	return ""
}

type downloadTools struct{ ytDLP, ffmpeg, ffprobe, deno string }

func discoverTools() downloadTools {
	dirs := dependencyDirs()
	t := downloadTools{ytDLP: findDependency("yt-dlp", dirs), deno: findDependency("deno", dirs)}
	for _, dir := range dirs {
		ffmpeg := findDependency("ffmpeg", []string{dir})
		ffprobe := findDependency("ffprobe", []string{dir})
		if ffmpeg != "" && ffprobe != "" {
			t.ffmpeg, t.ffprobe = ffmpeg, ffprobe
			break
		}
	}
	return t
}

func doctor(w io.Writer) bool {
	t := discoverTools()
	ok := true
	for _, tool := range []struct{ name, path, flag string }{
		{"yt-dlp", t.ytDLP, "--version"}, {"ffmpeg", t.ffmpeg, "-version"},
		{"ffprobe", t.ffprobe, "-version"}, {"deno", t.deno, "--version"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := errors.New("not found")
		if tool.path != "" {
			err = exec.CommandContext(ctx, tool.path, tool.flag).Run()
		}
		cancel()
		if err != nil {
			fmt.Fprintf(w, "%s: missing or not runnable\n", tool.name)
			ok = false
		} else {
			fmt.Fprintf(w, "%s: %s\n", tool.name, tool.path)
		}
	}
	if !ok {
		fmt.Fprintln(w, "These dependencies are needed for YouTube/TikTok only. See INSTALL.md.")
	}
	return ok
}

// Prefer a separate MP4/H.264 video and M4A audio, then a combined MP4.
// The private work directory lets FFmpeg merge tracks before the final MP4
// is size-checked and published without overwriting an existing download.
const mp4Format = "bv[ext=mp4][vcodec^=avc1]+ba[ext=m4a]/bv[ext=mp4]+ba[ext=m4a]/b[ext=mp4]/bv+ba/b"

func (t downloadTools) args(raw, platform string) []string {
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-playlist", "--match-filter", "!is_live",
		"--max-filesize", "512M", "--ffmpeg-location", filepath.Dir(t.ffmpeg),
		"--no-js-runtimes",
		"-f", mp4Format, "--merge-output-format", "mp4", "--remux-video", "mp4",
		"-o", "video.%(ext)s",
	}
	if platform == "youtube" {
		args = append(args, "--js-runtimes", "deno:"+t.deno)
	}
	return append(args, "--", raw)
}

func downloadLocal(ctx context.Context, raw, dest, path, platform string) (savedVideo, error) {
	return downloadWithTools(ctx, discoverTools(), raw, dest, path, platform)
}

// Treat provider diagnostics as untrusted; do not echo arbitrary stderr (which
// can include signed URLs). Keep only a small tail for known error categories.
type diagnosticTail struct{ text string }

func (d *diagnosticTail) Write(p []byte) (int, error) {
	const limit = 4096
	n := len(p)
	if n >= limit {
		d.text = string(p[n-limit:])
	} else {
		d.text = d.text[max(0, len(d.text)+n-limit):] + string(p)
	}
	return n, nil
}

func (d *diagnosticTail) failure() error {
	s := strings.ToLower(d.text)
	switch {
	case strings.Contains(s, "sign in"), strings.Contains(s, "login required"), strings.Contains(s, "private video"):
		return errors.New("the platform requires sign-in or does not allow anonymous access to this video")
	case strings.Contains(s, "video is unavailable"), strings.Contains(s, "video unavailable"), strings.Contains(s, "not available in your country"):
		return errors.New("the platform says this video is unavailable")
	case strings.Contains(s, "requested format is not available"), strings.Contains(s, "no video formats"):
		return errors.New("the platform did not offer a usable video format for this link")
	case strings.Contains(s, "error 429"), strings.Contains(s, "too many requests"):
		return errors.New("the platform is rate limiting requests; try again later")
	}
	return errors.New("yt-dlp could not download this video; check that it plays publicly and that the downloader is up to date")
}

func downloadWithTools(ctx context.Context, t downloadTools, raw, dest, path, platform string) (savedVideo, error) {
	if t.ytDLP == "" || t.ffmpeg == "" || t.ffprobe == "" || (platform == "youtube" && t.deno == "") {
		return savedVideo{}, errors.New("missing local download tools; run video-saver-mcp --doctor and see INSTALL.md")
	}
	work, err := os.MkdirTemp(dest, ".video-saver-work-*")
	if err != nil {
		return savedVideo{}, err
	}
	defer os.RemoveAll(work)
	cmd := exec.CommandContext(ctx, t.ytDLP, t.args(raw, platform)...)
	cmd.Dir = work
	cmd.WaitDelay = 2 * time.Second
	var diagnostic diagnosticTail
	cmd.Stderr = &diagnostic
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return savedVideo{}, ctx.Err()
		}
		if _, ok := err.(*exec.ExitError); !ok {
			return savedVideo{}, errors.New("could not start the local downloader; run video-saver-mcp --doctor")
		}
		return savedVideo{}, diagnostic.failure()
	}
	f, err := os.Open(filepath.Join(work, "video.mp4"))
	if err != nil {
		return savedVideo{}, errors.New("no MP4 was produced; the video may exceed the 512 MiB limit")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return savedVideo{}, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxDownload {
		return savedVideo{}, errors.New("video is unavailable or exceeds the 512 MiB download limit")
	}
	return saveMP4(f, st.Size(), dest, path, platform)
}
