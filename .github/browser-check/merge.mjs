// 把同一组各步的 Playwright 结果合成一份，并打印每个文件的条数。参数：输出文件 各步结果文件…
import { existsSync, readFileSync, writeFileSync } from 'node:fs';

const [out, ...parts] = process.argv.slice(2);
const read = parts.filter((p) => existsSync(p)).map((p) => JSON.parse(readFileSync(p, 'utf8')));
if (read.length === 0) {
  console.error('没有任何测试结果');
  process.exit(3);
}
// 统计数直接相加，用例树和全局错误顺次拼接。
const stats = { ...read[0].stats, duration: 0, expected: 0, flaky: 0, skipped: 0, unexpected: 0 };
for (const r of read) for (const k of ['duration', 'expected', 'flaky', 'skipped', 'unexpected']) stats[k] += r.stats[k];
const merged = { ...read[0], errors: read.flatMap((r) => r.errors), stats, suites: read.flatMap((r) => r.suites) };
// 只保留相对路径，方便两个目录对比。
writeFileSync(out, JSON.stringify(merged, null, 1));
const rows = {};
const walk = (suite, file) => {
  for (const spec of suite.specs ?? []) for (const t of spec.tests) (rows[file] ??= []).push(t.status);
  for (const child of suite.suites ?? []) walk(child, file);
};
for (const s of merged.suites) walk(s, s.file);
for (const [file, list] of Object.entries(rows)) {
  const count = (k) => list.filter((v) => v === k).length;
  console.log(`${file} 共${list.length} 通过${count('expected') + count('flaky')} 失败${count('unexpected')} 跳过${count('skipped')}`);
}
if (merged.errors.length > 0) console.log(`另有 ${merged.errors.length} 条加载错误`);
