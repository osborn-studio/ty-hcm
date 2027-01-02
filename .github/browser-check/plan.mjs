// 把这一轮的组按预计用时分到几台机器上，输出给工作流用的清单。用时取自以前的实际记录，没有记录的按两分钟算。
import { wanted } from './groups.mjs';

// 比较久的组，单位秒。其余按默认值。
const slow = {
  'access': 90, 'bank': 180, 'blocked': 180, 'both-card': 180, 'both-decline': 120, 'branches': 260, 'delay': 260, 'exit': 360,
  'freeze': 200, 'handled': 200, 'imports': 170, 'labor': 200, 'merge': 200, 'move': 620, 'object': 180, 'org01-access': 100,
  'org01-member': 220, 'org01-read': 100, 'org01-switch': 600, 'plain-card': 180, 'preview': 900, 'proxy': 180, 'rehire': 180,
  'rename': 200, 'supervisor': 200,
};
const cost = (name) => slow[name] ?? 120;
// 每台的目标用时。太短会把时间花在装环境上，太长则失败后重跑不划算。
const target = 600;
const names = wanted();
// 账套切换那组要另外装前端依赖，人工预览占用固定端口，都单独一台。
const alone = names.filter((n) => ['org01-switch', 'preview'].includes(n));
const rest = names.filter((n) => !alone.includes(n)).sort((a, b) => cost(b) - cost(a));
const count = Math.max(1, Math.min(rest.length, Math.ceil(rest.reduce((sum, n) => sum + cost(n), 0) / target)));
const bins = rest.length === 0 ? [] : Array.from({ length: count }, () => ({ groups: [], time: 0 }));
// 从久到短依次放进当前最空的一台。
for (const name of rest) {
  const bin = bins.reduce((a, b) => (b.time < a.time ? b : a));
  bin.groups.push(name);
  bin.time += cost(name);
}
const shards = [...bins.map((b) => b.groups), ...alone.map((n) => [n])].map((groups, i) => ({
  dev: groups.includes('org01-switch'), // 要用开发服务
  groups: groups.join(' '), // 依次跑的组
  id: String(i + 1).padStart(2, '0'), // 机器编号，也用作结果名
}));
console.log(JSON.stringify(shards));
