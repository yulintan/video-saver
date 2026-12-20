# Video Saver MCP

Video Saver lets your agent download public videos from Douyin, Xiaohongshu, WeChat Channels, YouTube, and TikTok. It saves the video on the computer running the MCP server and returns the file path.

## Install

Ask your agent to install Video Saver:

> Install Video Saver MCP from https://github.com/yulintan/video-saver

For YouTube and TikTok, install `yt-dlp` on the same computer and make sure it is on your agent's `PATH`. [yt-dlp installation guide](https://github.com/yt-dlp/yt-dlp#installation)

## Download a video

1. Open the video on a supported platform and choose **Share → Copy link**.
2. Paste the link into your agent and ask, “Download this video.” You can also paste the full share text if it contains the link.
3. Open the file at the path your agent returns.

Files are saved to `~/Downloads/video-saver/` by default. To choose another folder, set `VIDEO_SAVER_MCP_DOWNLOAD_DIR` for the MCP server. The size limit is 512 MiB per video.

YouTube and TikTok downloads support regular video links, YouTube Shorts, and short share links. The video must be available over HTTPS as a single MP4 containing both audio and video.

## MCP tools

- `download_video` saves a video from any supported platform and returns its local file path.
- `resolve_video` returns a download URL for Douyin, Xiaohongshu, or WeChat Channels.

<details>
<summary>Manual installation</summary>

Download and extract the release for your operating system. The executable runs without Go installed. [Latest release](https://github.com/yulintan/video-saver/releases/latest)

For Codex, replace the example path with the absolute path to the extracted executable, run the command, and reopen Codex.

```sh
codex mcp add video-saver -- "/absolute/path/to/video-saver-mcp"
```

For other agents, add a local MCP server, select the `stdio` transport, enter the executable path as the command, and leave the arguments empty.

</details>
