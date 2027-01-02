// 开测前把页面源码先转换一遍，避免第一条用例把首次编译的时间算成打开超时。
// 参数：页面地址 最多用时秒数。只读本机页面服务，超时就停，不算失败。
const [origin, limit = '120'] = process.argv.slice(2);
const end = Date.now() + Number(limit) * 1000;
// 已经排过队的路径和待取的路径。
const seen = new Set(), queue = [];
// 只收本站的绝对路径，同一路径只取一次。
function add(path) {
  if (path.startsWith('/') && !path.startsWith('//') && !seen.has(path)) { seen.add(path); queue.push(path); }
}
// 取一个文件，再找出它静态和动态引入的文件。
async function load(path) {
  const reply = await fetch(origin + path, { signal: AbortSignal.timeout(60_000) }).catch(() => undefined);
  const text = reply?.ok ? await reply.text().catch(() => '') : '';
  for (const hit of text.matchAll(/(?:from\s*|import\s*\(?\s*|src=)["'](\/[^"']+)["']/g)) add(hit[1]);
}
// 每条线依次取，队列空了稍等，所有线都空闲才结束。
let busy = 0;
async function line() {
  while (Date.now() < end) {
    const path = queue.shift();
    if (path) { busy++; await load(path); busy--; } else if (busy === 0) return; else await new Promise((done) => setTimeout(done, 50));
  }
}
add('/');
const start = Date.now();
await Promise.all(Array.from({ length: 8 }, line));
console.log(`页面预热 ${seen.size - queue.length} 个文件，用时 ${Math.round((Date.now() - start) / 1000)} 秒`);
process.exit(0);
