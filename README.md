# Video Saver MCP

**安装**：把这句话发给你的 Agent：

> 帮我装这个工具 https://github.com/yulintan/video-saver

**使用**：装好后，把视频链接发给 Agent：

> 帮我下载这个视频：<视频链接>

支持抖音、小红书和微信视频号。

<details>
<summary>手动安装</summary>

从 [Releases](https://github.com/yulintan/video-saver/releases/latest) 下载适合你电脑的版本并解压，不用安装 Go。

Codex：把下面的路径换成解压后的文件路径，运行后重新打开 Codex。

```sh
codex mcp add video-saver -- "/absolute/path/to/video-saver-mcp"
```

其他 Agent：添加本机 MCP，选择 stdio，命令填解压后的文件路径，参数留空。

</details>
