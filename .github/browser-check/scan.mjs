// 推送前扫一遍相对公开基线新增的每一行。参数：基线 待推的树 [内部词清单]。命中就以失败结束，只报文件和行，不打印密钥。
// 内部词清单（域名、公司名、服务器名等，每行一个）留在本机，不进仓库。
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { isIPv4 } from 'node:net';
import process from 'node:process';

const [base, tree, list] = process.argv.slice(2);
const git = (...args) => execFileSync('git', args, { encoding: 'utf8', maxBuffer: 1 << 30 });
const words = list ? readFileSync(list, 'utf8').split('\n').map((w) => w.trim().toLowerCase()).filter(Boolean) : [];
// 说明文档专用的地址、本机回环和任意地址不算。172.31.240 到 242 是安装演练在临时机器里自建的网段，不是任何真实服务器。
const open = /^(?:127\.|0\.0\.0\.0$|192\.0\.2\.|198\.51\.100\.|203\.0\.113\.|10\.0\.0\.1$|172\.31\.24[012]\.)/;
const address = (text) => !/<path|Chrome\//.test(text) && (text.match(/(?<![\d.])(?:\d{1,3}\.){3}\d{1,3}(?![\d.])/g) ?? []).some((ip) => isIPv4(ip) && !open.test(ip));
// 每条规则给出名称和判断。
const rules = [
  ['私钥', (t) => /-----BEGIN [A-Z ]*PRIVATE KEY/.test(t)],
  ['密钥或令牌', (t) => /\bAKIA[0-9A-Z]{16}\b|\bgh[pousr]_[A-Za-z0-9]{30,}|\bgithub_pat_|\bsk-[A-Za-z0-9_-]{24,}|\bxox[abp]-\d|\bcli_[a-f0-9]{16}\b/.test(t)],
  ['本机路径', (t) => /\/Users\/[A-Za-z]|\/Volumes\/[A-Za-z]/.test(t)],
  ['服务器地址', address],
  ['邮箱', (t) => (t.match(/[\w.+-]+@[\w-]+(?:\.[\w-]+)+/g) ?? []).some((m) => /\.(?:com|cn|net|io|ai)$/i.test(m) && !/@(?:[\w-]+\.)*(?:example\.\w+|anthropic\.com|github\.com)$/i.test(m))],
  ['内部词', (t) => words.some((w) => t.toLowerCase().includes(w))],
];
const hits = [];
let file = '', line = 0;
// 依赖锁定文件由包管理器生成，只有校验值，不逐行看。
for (const text of git('diff', '--no-color', '--unified=0', base, tree, '--', '.', ':(exclude)*pnpm-lock.yaml', ':(exclude)*go.sum').split('\n')) {
  if (text.startsWith('+++ ')) file = text.slice(6);
  else if (text.startsWith('@@')) line = Number(/\+(\d+)/.exec(text)[1]);
  else if (text.startsWith('+')) {
    for (const [name, test] of rules) if (test(text)) hits.push(`${name} ${file}:${line}`);
    line++;
  }
}
// 新增文件的名字也要看。
for (const path of git('-c', 'core.quotepath=off', 'diff', '--name-only', '--diff-filter=AR', base, tree).split('\n')) {
  if (words.some((w) => path.toLowerCase().includes(w)) || /(?:^|\/)\.env(?:\.|$)|\.(?:pem|key|p12)$/.test(path)) hits.push(`文件名 ${path}`);
}
console.log(hits.length > 0 ? `推送前扫描命中 ${hits.length} 处：\n${hits.join('\n')}` : '推送前扫描没有发现不该公开的内容');
process.exitCode = hits.length > 0 ? 1 : 0;
