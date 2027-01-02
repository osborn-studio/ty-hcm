// 检查机上的页面服务，规则与部署用的网页服务一致：接口转给后端，其余给静态文件，找不到就回入口页。
// 参数：页面目录 页面端口 后端端口。只监听本机。
import { createReadStream, statSync } from 'node:fs';
import { createServer, request } from 'node:http';
import { extname, join, normalize } from 'node:path';
import process from 'node:process';

const [root, web, api] = process.argv.slice(2);
// 页面会用到的文件类型。
const types = {
  '.css': 'text/css; charset=utf-8',
  '.gif': 'image/gif',
  '.html': 'text/html; charset=utf-8',
  '.ico': 'image/x-icon',
  '.jpg': 'image/jpeg',
  '.js': 'text/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.png': 'image/png',
  '.svg': 'image/svg+xml',
  '.ttf': 'font/ttf',
  '.wasm': 'application/wasm',
  '.webp': 'image/webp',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
};

// 每个接口请求记一行，查问题时看先后和结果。只记时间、方法、路径和状态，不记参数、正文和令牌，很长的编号也盖掉。
function record(req, res, path) {
  const start = Date.now();
  const shown = path.replaceAll(/[\w-]{24,}/g, '*');
  res.on('close', () => {
    const state = res.writableFinished ? res.statusCode : '页面中断';
    console.log(`请求 ${new Date(start).toISOString().slice(11, 23)} ${req.method} ${shown} ${state} ${Date.now() - start}ms`);
  });
}

// 原样转给后端，每次新建连接，避免复用到后端刚关掉的连接。
function forward(req, res) {
  const headers = { ...req.headers, host: `127.0.0.1:${api}` };
  delete headers.connection;
  const up = request({ agent: false, headers, host: '127.0.0.1', method: req.method, path: req.url, port: api }, (reply) => {
    const back = { ...reply.headers };
    delete back.connection;
    res.writeHead(reply.statusCode, back);
    reply.pipe(res);
  });
  // 后端没应答时给 502，页面按正常的服务出错处理。
  up.on('error', () => { if (res.headersSent) res.destroy(); else res.writeHead(502).end(); });
  // 页面先断开时不再占着后端。
  res.on('close', () => up.destroy());
  req.pipe(up);
}

// 找到实际文件。路径跑到目录外面或者没有这个文件，都回入口页。
function locate(path) {
  const file = normalize(join(root, path));
  try {
    if (file.startsWith(`${root}/`) && statSync(file).isFile()) return file;
  } catch {
    return join(root, 'index.html');
  }
  return join(root, 'index.html');
}

// 带指纹的文件长期缓存，入口页每次重新核对，与部署时相同。
function send(res, path) {
  const file = locate(path);
  res.writeHead(200, {
    'Cache-Control': /^\/(?:js|jse|css)\//.test(path) ? 'public, max-age=31536000, immutable' : 'no-cache',
    'Content-Length': statSync(file).size,
    'Content-Security-Policy': "frame-ancestors 'self'",
    'Content-Type': types[extname(file)] ?? 'application/octet-stream',
    'Referrer-Policy': 'no-referrer',
    'X-Content-Type-Options': 'nosniff',
  });
  createReadStream(file).pipe(res);
}

createServer((req, res) => {
  const path = decodeURIComponent(new URL(req.url, 'http://local').pathname);
  if (/^\/(?:admin|agent)\/v1(?:\/|$)/.test(path)) {
    record(req, res, path);
    forward(req, res);
  } else send(res, path);
}).listen(Number(web), '127.0.0.1');
