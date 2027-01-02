// 汇总各台机器的结果。参数：结果总目录。列出每组条数、失败明细和没跑到的组，有一项不齐就以失败结束。
import { appendFileSync, existsSync, readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import process from 'node:process';

import { wanted } from './groups.mjs';

const [dir] = process.argv.slice(2);
// 每台机器一个子目录，里面的文件名各不相同，平铺成一张表。
const files = new Map();
for (const one of readdirSync(dir, { withFileTypes: true })) {
  if (one.isDirectory()) for (const name of readdirSync(join(dir, one.name))) if (name !== 'done.tsv') files.set(name, join(dir, one.name, name));
}
const plain = (text) => String(text ?? '').replaceAll(/\u001B\[\d+m/g, '').replaceAll(/\s+/g, ' ').slice(0, 400);
// 人事组每行一条用例：文件、用例、结果、毫秒、位置、原因。
const personnel = (file) => readFileSync(file, 'utf8').split('\n').filter(Boolean).map((line) => {
  const [, title, state, , at, why = ''] = line.split('\t');
  return { at, state, title, why };
});
// 组织平台组是测试工具的结果文件，逐条摊平。条件跳过和前一条没过要分开记。
function platform(file) {
  const rows = [];
  const walk = (suite, above) => {
    for (const spec of suite.specs ?? []) for (const t of spec.tests) {
      const last = t.results.at(-1); const place = last?.error?.location;
      const skip = t.annotations?.some((a) => a.type === 'skip' || a.type === 'fixme');
      const state = { expected: '通过', flaky: '通过', skipped: skip ? '跳过' : '没跑到', unexpected: '失败' }[t.status];
      rows.push({ at: place ? `${place.file.split('/').pop()}:${place.line}` : `${spec.file}:${spec.line}`, state, title: [...above, spec.title].join(' › '), why: state === '失败' ? plain(last?.error?.message) : '' });
    }
    for (const child of suite.suites ?? []) walk(child, [...above, child.title]);
  };
  const data = JSON.parse(readFileSync(file, 'utf8'));
  for (const suite of data.suites) walk(suite, []);
  for (const error of data.errors ?? []) rows.push({ at: '', state: '失败', title: '加载错误', why: plain(error.message) });
  return rows;
}
const states = ['通过', '失败', '没跑到', '跳过'];
const total = Object.fromEntries(states.map((s) => [s, 0]));
const table = [], detail = [], missing = [];
for (const name of wanted()) {
  const one = files.get(`per-${name}.tsv`), two = files.get(`other-${name}.json`);
  const rows = one ? personnel(one) : (two ? platform(two) : []);
  // 没有任何用例记录就是没跑到，不能算通过。
  if (rows.length === 0) { missing.push(name); continue; }
  const count = Object.fromEntries(states.map((s) => [s, rows.filter((r) => r.state === s).length]));
  for (const s of states) total[s] += count[s];
  table.push(`| ${name} | ${states.map((s) => count[s]).join(' | ')} |`);
  for (const r of rows) if (r.state !== '通过') detail.push(`- ${name}：${r.state} ${r.title}（${r.at}）${r.why}`);
}
const source = existsSync(new URL('source.txt', import.meta.url)) ? readFileSync(new URL('source.txt', import.meta.url), 'utf8').trim() : '未知';
const text = [
  `被测提交 ${source}`, '', `| 组 | ${states.join(' | ')} |`, '|---|---|---|---|---|', ...table,
  `| 合计 ${table.length} 组 | ${states.map((s) => total[s]).join(' | ')} |`, '',
  missing.length > 0 ? `没有结果的组：${missing.join(' ')}` : '每一组都有结果。', '', ...detail, '',
].join('\n');
console.log(text);
if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, text);
process.exitCode = missing.length > 0 || total['失败'] > 0 || total['没跑到'] > 0 ? 1 : 0;
