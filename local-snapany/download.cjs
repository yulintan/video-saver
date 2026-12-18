const { chromium } = require('playwright-core');
const fs = require('node:fs/promises');

async function run() {
  let input = '';
  for await (const chunk of process.stdin) input += chunk;
  const { url, file } = JSON.parse(input);
  const b = await chromium.launch({ channel: process.env.VIDEO_SAVER_CHROMIUM_CHANNEL || 'chrome', headless: true, chromiumSandbox: true });
  try {
    const p = await b.newPage({ locale: 'zh-CN', acceptDownloads: true });
    const r = await p.goto('https://snapany.com/zh/wechat-channels-downloader', {
      waitUntil: 'domcontentloaded', timeout: 12000,
    });
    if (!r?.ok() || new URL(p.url()).origin !== 'https://snapany.com') throw Error('unavailable');
    const main = p.locator('main');
    await main.getByRole('textbox', { name: '粘贴视频号分享链接' }).fill(url, { timeout: 5000 });
    if (await main.getByText(/人机验证|访问受限|请求过于频繁/).first().isVisible()) throw Error('blocked');
    await main.getByRole('button', { name: '开始解析', exact: true }).click({ timeout: 5000 });
    const link = main.getByRole('link', { name: '下载视频', exact: true }).first();
    const blocked = main.getByText(/人机验证|访问受限|请求过于频繁/).first();
    await link.or(blocked).first().waitFor({ state: 'visible', timeout: 15000 });
    if (await blocked.isVisible()) throw Error('blocked');
    const href = new URL(await link.getAttribute('href'), p.url());
    if (href.origin !== 'https://finder.video.qq.com' || href.username || href.password) throw Error('invalid_media');
    // The visible download link opens an inline MP4 tab in Chrome. Stream
    // that same HTTPS link to disk; never call SnapAny's internal endpoints.
    const limit = 64 * 1024 * 1024;
    const media = await fetch(href, {
      redirect: 'error',
      signal: AbortSignal.timeout(16000),
      headers: { Referer: 'https://snapany.com/' },
    });
    if (!media.ok || !media.body || Number(media.headers.get('content-length')) > limit) throw Error('invalid_media');
    const out = await fs.open(file, 'w');
    let total = 0;
    try {
      for await (const chunk of media.body) {
        total += chunk.length;
        if (total > limit) throw Error('invalid_size');
        await out.writeFile(chunk);
      }
    } finally {
      await out.close();
    }
    const s = await fs.stat(file);
    if (s.size < 16 || s.size > 64 * 1024 * 1024) throw Error('invalid_size');
    const fd = await fs.open(file, 'r');
    try {
      const header = Buffer.alloc(12);
      await fd.read(header, 0, header.length, 0);
      if (header.toString('ascii', 4, 8) !== 'ftyp') throw Error('not_mp4');
    } finally {
      await fd.close();
    }
  } finally {
    await b.close();
  }
}
run().catch(e => {
  const known = ['blocked','unavailable','invalid_media','invalid_size','not_mp4'];
  console.error(known.includes(e.message) ? e.message : 'browser_or_download_failed');
  process.exitCode = 1;
});
