# Install Video Saver MCP

[简体中文](INSTALL.zh-CN.md)

Send your agent “Install this tool for me: https://github.com/yulintan/video-saver”. The agent should perform these steps on your computer, where the MCP server will run. You do not need Go or a custom PATH.

## 1. Install and verify

1. Choose the latest stable version from [GitHub Releases](https://github.com/yulintan/video-saver/releases). Use `darwin` for macOS, `linux` for Linux, or `windows` for Windows. Choose `amd64` for 64-bit Intel/AMD, or `arm64` for Apple silicon and other ARM64 computers. macOS and Linux archives end in `.tar.gz`; Windows archives end in `.zip`.
2. Download the archive and `SHA256SUMS` from the same release. Check the archive's SHA-256 before extracting: `shasum -a 256 <archive>` on macOS, `sha256sum <archive>` on Linux, or `Get-FileHash -Algorithm SHA256 <archive>` in PowerShell. Put the executable in a stable user directory, such as `~/.local/bin/video-saver-mcp` or `%LOCALAPPDATA%\Video Saver\video-saver-mcp.exe`. On macOS/Linux, make it executable.
3. For YouTube and TikTok, the agent should install any missing dependencies during setup. Do not reinstall working copies.

   | Platform | Install missing dependencies |
   | --- | --- |
   | macOS | With Homebrew, use `brew install yt-dlp ffmpeg deno` (pass only the missing packages). |
   | Windows | Use `winget install --exact --source winget --id <ID>` for the missing packages: `yt-dlp.yt-dlp`, `Gyan.FFmpeg`, and `DenoLand.Deno`. |
   | Linux | Install FFmpeg (including ffprobe) with the distribution's package manager. Use the official [yt-dlp installation guide](https://github.com/yt-dlp/yt-dlp/wiki/Installation) for a package or executable that includes the YouTube JavaScript components, and the official [Deno installation guide](https://docs.deno.com/runtime/getting_started/installation/) for Deno. User binaries can go in `~/.local/bin`. Linuxbrew is also an option where available. |

   Only YouTube needs Deno. Hongguo public clips, Douyin, Xiaohongshu, and WeChat Channels need none of these dependencies. If a package manager itself needs installing, ask the user first or set up the platforms that do not need it.
4. Run the actual executable with `--version` and `--doctor`. The second command prints which dependencies it can find and run. Fix missing dependencies before marking YouTube or TikTok ready; do not change the user's global PATH. Older releases do not support these checks.
5. If macOS blocks a browser-downloaded copy, verify its source and checksum, then let the user decide whether to use [Apple's approval steps](https://support.apple.com/102445). Do not disable Gatekeeper or remove quarantine metadata. These releases are not notarized.

## 2. Add it to your agent

Replace `/absolute/path/to/video-saver-mcp` with the actual absolute path. On Windows use the `.exe` path. Preserve existing MCP entries, then reload or restart the client and check that `video-saver` connects.

- **Codex**: `codex mcp add video-saver -- "/absolute/path/to/video-saver-mcp"`. Check with `codex mcp get video-saver`. If the app uses a different configuration, add the same stdio command in its MCP settings.
- **Claude Code**: `claude mcp add --transport stdio --scope user video-saver -- "/absolute/path/to/video-saver-mcp"`. Check with `claude mcp get video-saver`. See [Claude Code MCP docs](https://code.claude.com/docs/en/mcp).
- **Antigravity**: `agy mcp add video-saver "/absolute/path/to/video-saver-mcp"`. Check with `agy mcp list`. For GUI setup, open the client's MCP configuration and merge the entry below. See [Antigravity MCP docs](https://antigravity.google/docs/mcp/).
- **Cursor**: Add it in MCP settings or merge the entry below into `~/.cursor/mcp.json` (`%USERPROFILE%\.cursor\mcp.json` on Windows). See the [Cursor MCP guide](https://cursor.com/guides/coding-agent-mcp).

```json
{
  "mcpServers": {
    "video-saver": {
      "command": "/absolute/path/to/video-saver-mcp",
      "args": []
    }
  }
}
```

In Windows JSON, you can use a path like `C:/Users/your-name/AppData/Local/Video Saver/video-saver-mcp.exe`. Other clients with local stdio MCP support can use the same command and no arguments.

## 3. Download a video

In chat, say “Download this video: <link>”. The agent can confirm the connection without downloading a video. Save only videos the user asks to save and has permission to keep.
