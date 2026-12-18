# Video Saver MCP

## 1. 安装 MCP

从 [GitHub Releases](https://github.com/yulintan/video-saver/releases) 下载对应系统和架构的压缩包，解压得到 `video-saver-mcp`。也可以用 Go 1.25 或更新版本从源码构建：

```sh
git clone https://github.com/yulintan/video-saver.git
cd video-saver
make mcp
```

## 2. 加入 Agent

**Codex**：在项目目录运行下面的命令，然后重新打开 Codex。若用的是下载版，把命令里的路径换成解压后文件的绝对路径。

```sh
codex mcp add video-saver -- "$PWD/bin/video-saver-mcp"
```

**其他 Agent**：添加一个 `stdio` MCP，Command 填二进制文件的绝对路径，Args 留空。例如：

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

## 3. 让 Agent 下载

把抖音、小红书或微信视频号的分享链接发给 Agent，例如：

> 用 video-saver 的 download_video 下载这个视频，把文件路径告诉我：<视频分享链接>

`download_video` 把 MP4 保存到本机 `~/Downloads/video-saver/`。只要链接、不保存文件时，让 Agent 用 `resolve_video`。请只下载你有权保存的内容。
