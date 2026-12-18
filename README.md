# video-saver

A Go service that resolves Douyin (TikTok China) share links and proxies the video stream, paired with a WeChat Mini Program frontend.

## How it works

1. User pastes a `v.douyin.com` share link into the Mini Program
2. Server fetches the page with a mobile User-Agent, extracts the video URI from the HTML
3. Returns a `/play/{uri}` proxy URL that streams the video from Douyin's CDN
4. User previews the video and downloads it to their camera roll

## Structure

```
main.go               # Go HTTP server
Dockerfile            # Two-stage build (golang:1.24-alpine → alpine)
Makefile              # build / push / deploy targets
k8s/                  # Kubernetes manifests (Deployment, Service, Ingress)
miniprogram/          # WeChat Mini Program source
.env.example          # Environment variable template
```

## Configuration

Copy `.env.example` to `.env` and fill in your values:

```
HOST=https://your-domain.com
CLUSTER=your-k8s-context
IMAGE=your-registry/video-saver
```

## Run locally

Use a loopback-only port distinct from SSH forwards and deployed instances:

```bash
./run-local
```

Open http://127.0.0.1:18765. The command runs from the repository root so
the server loads the intended .env file. If you update YUANBAO_COOKIE, stop
and rerun the local process; a Chrome login does not update .env. Do not share
cookie values or screenshots that show them. An upstream 401 means Yuanbao
rejected the request, not necessarily that Chrome is logged out.

## Deploy

```bash
make k8s-secret-yaml                                # only writes local Secret YAML
make k8s-secret CLUSTER=your-k8s-context             # explicitly apply/update Secret
make deploy CLUSTER=your-k8s-context TAG=v20261218-1 # build → push → roll out Deployment
```

`make deploy` only updates the Deployment and does not read `.env`, update
the Secret, or modify the Service, Ingress, or DNS. To deploy an already
published image, use `make k8s-deploy CLUSTER=your-k8s-context TAG=...`.
The namespace and image pull credentials must already exist. Set
`ENV_FILE` if your local secret inputs are not in `.env`.

## API

`POST /api/resolve`

```json
{ "url": "https://v.douyin.com/AzJuA9Rl9eE/" }
```

```json
{ "ok": true, "videoUrl": "https://your-domain.com/play/v0300fg1..." }
```

`GET /play/{uri}` — proxies the video stream from Douyin CDN.

## WeChat Mini Program

Source is in `miniprogram/`. Open with WeChat DevTools, set your AppID in `project.config.json`.

Whitelist `https://your-domain.com` under:
- request合法域名
- downloadFile合法域名

### mtotech + SnapAny（Mac 本机自用）

需要 Node.js 和已经安装的 Google Chrome。在项目目录启动：

```sh
(cd local-snapany && npm ci --ignore-scripts --no-audit --no-fund) && ./run-local --snapany-local
```

打开 http://127.0.0.1:18765，粘贴有权下载的微信视频号 `https://weixin.qq.com/sph/...` 分享链接，点「预览」。本机模式和独立的 /wechat/ 私人服务优先将去掉查询参数的短链发给 mtotech，优先下载腾讯 H.264 MP4，备选 H.265。单次 mtotech 流程最多 30 秒，文件上限 512 MiB。失败后将短链交给 SnapAny 网页，在独立的后台 Chrome 会话中操作网页，读取可见的下载链接，然后从本机返回 MP4。每次仅处理一条、只保留最后一个 MP4，正常退出时清理临时文件。遇到验证码、限流或网页错误不重试；未调用计费 API。常规 `./run-local` 不启用此模式，抖音和小红书仍走原流程。不要用于公开部署。

### 服务器上的个人视频号入口

密码保护路径为 `/wechat/`。它与公开站独立部署；未验证过的镜像不要添加路由。镜像需要 Playwright Chromium 的沙箱。只通过 HTTPS 发布，应用读取 Kubernetes Secret 中的密码 SHA-256 摘要，不读取微信或 SnapAny Cookie。未授权的解析、下载及预览请求均返回 401。一个实例一次只跑一条任务。

`deploy/private/deployment.yaml` 是独立 Deployment；`deploy/private/route.yaml` 是验证成功后添加的路径路由。原来的 Service、Ingress 和 DNS 不需要修改。

### Kubernetes 公开站

主站无需登录，视频号短链由 mtotech 解析，不使用元宝或 SnapAny。每次解析生成独立随机路径，通过本站流式读取腾讯视频。链接保存在单个 Pod 内存中，最多保留 10 分钟，重启后需重新解析。每个 Pod 最多同时保留 64 个解析任务和链接。独立私人服务保持 0 副本，无需配置其路由。

### Generate a local Kubernetes Secret YAML

Run `./scripts/render-k8s-secret` to read `.env` and write
`.secrets/video-saver-env.yaml` (mode `0600`). It creates a Kubernetes
`Secret` in YAML only; it does not apply anything to the cluster. The
`.secrets/` directory is excluded from Git and Docker. Kubernetes Secret
`data` is base64-encoded, not encrypted; never publish the generated file.
A tracked, empty template is at `deploy/config/video-saver-env.example.yaml`.
