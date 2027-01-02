// 给出人事用例的分组。参数：前端目录 [组名]。每行 组名｜PER_ROUND｜开关｜各阶段（制表符分开）。
// 大部分分组来自仓库的 round.mjs，这里只补它没有命中的用例。
import { execFileSync } from 'node:child_process';

const [dir, only] = process.argv.slice(2);
const text = execFileSync('node', ['e2e/personnel/round.mjs', '--list'], { cwd: dir, encoding: 'utf8' });
const rows = text.split('\n').filter(Boolean).map((line) => {
  const [head, ...steps] = line.split(' → ');
  const [name, ...flags] = head.trim().split(/\s+/);
  return { flags, name, round: name, steps };
});
const merge = 'merge:第二组.*合并|两份原工号';
const matrix = ['LIFECYCLE', 'MOVE_MATRIX'];
// 补充分组。signal: 开头的阶段只推进隔离环境的业务日，不跑用例。
const extra = [
  ['desk', 'desk', ['LIFECYCLE'], 'desk:独立审批'],
  ['desk-empty', 'desk-empty', [], 'desk:工作台无'],
  ['lists', 'lists', ['LIFECYCLE'], 'employment-list'],
  ['handled', 'handled', matrix, merge, 'correction:拆回', 'correction:已办事项筛选'],
  ['both-decline', 'both-card', ['LIFECYCLE', 'REPAIR'], merge, 'repair:P84 .*退回'],
  // 到期未交接由仓库的 retain 分组验。原来补的那份借用 settle 的前置，推进到清除日时经办授权已过期，打不开页面。
  ['days', 'days', [...matrix, 'CHECK_DAYS'], 'matrix:扩展(送审|接收|终审)-(调店|撤回)', 'matrix:按日复核-执行以前', 'matrix:扩展执行-调店', 'matrix:按日复核-回看'],
  ['race', 'race', [...matrix, 'CHECK_DAYS'], 'matrix:扩展送审-撤回', 'matrix:两人同时处理'],
  ['self', 'self', [], 'self'],
];
for (const [name, round, flags, ...steps] of extra) rows.push({ flags, name, round, steps });
for (const r of rows) if (!only || r.name === only) console.log([r.name, r.round, r.flags.join(' '), ...r.steps].join('\t'));
