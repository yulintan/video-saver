# 安装 Video Saver MCP

[English](INSTALL.md)

给 Agent 发「帮我装这个工具 https://github.com/yulintan/video-saver」即可。下面的步骤由有本机终端权限的 Agent 执行，不需要用户安装 Go、改 PATH，或知道 MCP 工具名称。云端聊天无法替用户修改桌面客户端。

## 1. 安装并检查

1. 检测运行 MCP 的机器和架构（不是 Agent 云端的机器）。在 [GitHub Releases](https://github.com/yulintan/video-saver/releases) 选最新稳定版：Mac 为 `darwin`，Linux 为 `linux`，Windows 为 `windows`；Intel/AMD 64 位选 `amd64`，Apple Silicon 或 ARM64 选 `arm64`。Mac/Linux 资产为 `.tar.gz`，Windows 为 `.zip`。如果该版没有相应的资产，不要用别的平台版本替代。
2. 从同一个 Release 下载对应的压缩包和 `SHA256SUMS`，核对该文件的 SHA-256 再解压。Mac 用 `shasum -a 256 <压缩包>`，Linux 用 `sha256sum <压缩包>`，Windows PowerShell 用 `Get-FileHash -Algorithm SHA256 <压缩包>`。把可执行文件放在稳定的用户目录（Mac/Linux 可用 `~/.local/bin/video-saver-mcp`；Windows 可用 `%LOCALAPPDATA%\Video Saver\video-saver-mcp.exe`），Unix 文件需有执行权限。
3. 若要使用 YouTube/TikTok，由 Agent **同时安装**下面缺少的依赖。已经装好的不用重装。默认不在第一次下载时后台安装或执行未知脚本。

   | 平台 | 安装依赖 |
   | --- | --- |
   | macOS | 有 Homebrew 时用 `brew install yt-dlp ffmpeg deno`，只传缺少的包名。 |
   | Windows | 用 `winget install --exact --source winget --id <ID>`，依次使用缺少的 `yt-dlp.yt-dlp`、`Gyan.FFmpeg`、`DenoLand.Deno`。 |
   | Linux | 从发行版包管理器安装 FFmpeg（包含 ffprobe）；用 [yt-dlp 官方安装指引](https://github.com/yt-dlp/yt-dlp/wiki/Installation) 选择与架构匹配、含 YouTube JS 组件的包或官方可执行文件，用 [Deno 官方安装指引](https://docs.deno.com/runtime/getting_started/installation/) 安装 Deno。用户级二进制可放 `~/.local/bin`。有可用的 Linuxbrew 时，同样可安装三个公式。 |

   Deno 仅用于 YouTube。红果公开片段、抖音、小红书和微信视频号不需要这些依赖。没有相应包管理器时，Agent 应先问用户是否同意补装，或完成无需依赖的四个平台。
4. 用实际绝对路径运行 `video-saver-mcp --version` 和 `video-saver-mcp --doctor`。后者应列出依赖的实际路径；缺失时补齐后再检查，不需要改用户的全局 PATH。旧 Release 不支持这些检查命令，不要把它当成已通过验证的新版本。
5. 如果浏览器下载的版本被 macOS 拦截，保留系统保护。核对来源和校验值后，由用户决定是否通过 [Apple 的单个应用批准流程](https://support.apple.com/102445) 放行。不要关闭 Gatekeeper，也不要移除隔离标记。当前未提供 Apple 公证安装包。

## 2. 加到用户正在用的 Agent

下方的 `/absolute/path/to/video-saver-mcp` 都要替换为真实绝对路径。用 PowerShell 时，可执行文件路径是 `.exe`，保留引号。在客户端已有配置里只新增或更新 `video-saver`，不要覆盖其他 MCP 服务。配置后重新打开或刷新客户端，确认 MCP 已连接。

- **Codex CLI / App**：`codex mcp add video-saver -- "/absolute/path/to/video-saver-mcp"`，然后用 `codex mcp get video-saver` 检查。App 使用不同的配置目录时，在它的 MCP 设置添加相同的 stdio 命令。
- **Claude Code**：`claude mcp add --transport stdio --scope user video-saver -- "/absolute/path/to/video-saver-mcp"`，然后用 `claude mcp get video-saver` 检查。见 [Claude Code MCP 文档](https://code.claude.com/docs/en/mcp)。
- **Antigravity**：`agy mcp add video-saver "/absolute/path/to/video-saver-mcp"`，然后用 `agy mcp list` 检查。只有图形界面时，从 MCP 设置打开当前客户端的配置（位置随版本而异），按下方 JSON 合并。见 [Antigravity MCP 文档](https://antigravity.google/docs/mcp/)。
- **Cursor**：通过 MCP 设置添加本地 MCP，或把下方条目合并进用户级 `~/.cursor/mcp.json`（Windows 为 `%USERPROFILE%\.cursor\mcp.json`）。见 [Cursor MCP 指引](https://cursor.com/guides/coding-agent-mcp)。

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

Windows 的 JSON 路径可写成 `C:/Users/your-name/AppData/Local/Video Saver/video-saver-mcp.exe`。其他支持本地 stdio MCP 的客户端也可用同样的命令和空参数。

## 3. 开始使用

回到聊天说「帮我下载这个视频：<链接>」。确认 Agent 已连接即可，不需要为了检查安装自动下载视频。只在用户要求保存时下载，并只保存用户有权保存的内容。
