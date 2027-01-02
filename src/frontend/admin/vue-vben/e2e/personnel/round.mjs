// 事项 58 分组命令。每次只建一个一次性环境，组内按依赖顺序执行，不自动跑全轮。
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:net';
import process from 'node:process';
import { fileURLToPath } from 'node:url';

const cwd = fileURLToPath(new URL('../../', import.meta.url));
const life = 'LIFECYCLE';
const exit = `${life} EXIT`;
const matrix = `${life} MOVE_MATRIX`;
const branch = 'BRANCH_FIXTURE';
const repair = ' REPAIR';
const second = `${branch} REHIRE_COMPANY=co2`;
const merge = 'merge:第二组.*合并|两份原工号';
const phases = new Map();

// 语法为“文件简称:标题正则”。显式分段，上一段失败后不冒充下段已办。
function group(name, flags, ...steps) {
  if (phases.has(name) || steps.length === 0)
    throw new Error(`重复或空组 ${name}`);
  phases.set(name, { flags, steps });
}

// 既有前后端主线，不包括同时审批的竞态用例。
group('entry', '', 'entry:经办 HR 登录|员工本人填报|新同事');
group(
  'supervisor',
  `${exit} EXIT_DELAY`,
  'round-opening:P57 ',
  'figures:图17',
  'entry:P57 ',
);
// 满编下普通单和劳务单不能共享员工，免占依据在真正审批前另读。
group('full', '', 'entry:经办 HR 登录|员工本人填报|新同事逐项核验');
group(
  'exempt',
  'REPAIR',
  'entry:经办 HR 登录|员工本人填报|新同事逐项核验',
  'repair:P27 ',
  'entry:新同事独立审批|新同事确认到岗',
);
group(
  'labor',
  matrix + repair,
  'round-arrival:全职转劳务分别',
  'repair:P41 ',
  'matrix:扩展(终审|执行)-用工-',
  'round-arrival:次日转劳务',
);
group(
  'freeze',
  matrix + repair,
  'matrix:扩展(送审|终审)-取消-调薪',
  'round-numbers:生效日前锁定',
  'repair:P118 ',
);
for (const side of ['a', 'b']) {
  group(`number-${side}`, '', 'round-numbers:P119 ');
  group(`waiting-${side}`, '', 'round-numbers:P120 ');
}
group('pages', '', 'pages');
group('branches', branch, 'branches');
group('imports', 'INTAKE_FIXTURE', 'intake');
group('blocked', 'INTAKE_FIXTURE CHECK_ACCESS', 'blocked');
group(
  'resign',
  `${life} CHECKS`,
  'checks:双项补交 本人先申报',
  'round-owner:先核八项',
  'checks:双项补交 只改两项',
  'round-owner:补交后只核关联项',
);
group('checks', `${life} CHECKS`, 'checks:名册与补交');
group('access', `${life} CHECKS=access`, 'checks:保存后门店');
group('roles', life, 'roles');
group('profile', life, 'profile');
group('merge', matrix, merge, 'correction:拆回');
group('rename', matrix + repair, 'correction:资料更正|资料首次', 'repair:P43 ');
group('move', `${matrix} CHECK_DAYS`, 'matrix:扩展|已办事项筛选|同窗退出');
group('pay', life, 'employment');
group('exit', exit, 'exit');
group('delay', `${exit} EXIT_DELAY`, 'exit-delay');
group('proxy', `${exit} EXIT_DELAY`, 'figures');
group(
  'object',
  `${exit} EXIT_DELAY REPAIR`,
  'figures:图17|图09',
  'repair:P76 ',
);
group('both-card', life + repair, merge, 'repair:P84 .*核准');
group('plain-card', life + repair, 'repair:P66 .*核准');
group('rehire', `${branch} REHIRE_COMPANY=co1`, 'rehire');
group('bank', `${second} REHIRE_CHANGE_CARD`, 'rehire');
group('draft', life + repair, 'repair:P87 ');
for (const [key, result] of [
  ['card', '核准'],
  ['decline', '退回'],
])
  group(key, life + repair, `repair:P66 .*${result}`);

// 回归重点。预检负例、顺序互换、两处置分支和保留期各自新库。
group('first', life, 'round-opening:甲先送核');
group('second', life, 'round-opening:乙先发单|乙发单前置');
group('invalid', life, 'round-opening:预检拒绝');
group('pair', life, 'round-opening:同名双行');
group('proof-only', life, 'round-owner:仅证明缺身份证');
group('legacy', life, 'round-owner:旧档补号');
for (const key of ['names', 'same-name'])
  group(key, life, 'round-owner:批准后新同名|双件判别后');
group(
  'witness',
  `${exit} EXIT_DELAY`,
  'figures:图17|图09',
  'round-witness:P52 ',
);
group('depart', '', 'round-owner:离任后正常单|交接后回读');
group('handover', '', 'round-owner:离任前门店');
group('draft-only', '', 'round-owner:只有草稿接手权');
group('ambiguous', '', 'round-owner:重名不允许误转');
group(
  'exit-owner',
  exit,
  'exit:离职分支发起|离职退回',
  'round-owner:原经办工作结束|离职接手原交接',
);
group(
  'move-owner',
  matrix + repair,
  'matrix:扩展送审-转正|扩展退回转正',
  'round-owner:原经办工作结束',
  'repair:P94 ',
  'round-owner:接手转正',
  'matrix:扩展终审-转正|扩展执行-转正',
);
group(
  'move-right',
  matrix + repair,
  'matrix:扩展(送审|接收|终审)-调店-',
  'round-access:原确认人临时',
  'round-access:原确认人重新授权',
  'round-access:原确认人重授后',
);
group(
  'exit-right',
  exit + repair,
  'round-access:原确认人临时',
  'round-access:原确认人重新授权',
  'round-access:原确认人重授后',
);
group('directory', life + repair, 'repair:P73 ');
group('export', life, 'round-access:文件过期');
for (const side of ['a', 'b'])
  group(`merge-${side}`, `${exit} CHECKS=access`, merge, 'round-exit:并档选择');
for (const result of ['actual', 'returned', 'withdrawn'])
  group(result, branch, `round-arrival:已报到按实改期 ${result}`);
group(
  'plan',
  branch,
  'branches:分支(计划|批准|回查)改期',
  'round-arrival:新日重新',
);
group('reduce', branch, 'round-arrival:送审后缩编');
group('middle', branch, 'round-arrival:中间日锁定');
group(
  'reopen',
  branch,
  'branches:分支真实锁期|分支独立终止|分支终止回查',
  'round-arrival:解锁重开',
);
group(
  'trip',
  second,
  'rehire',
  'round-shared:P37 ',
  'rehire:返聘全程 (核验送审|独立审批|查验到岗)',
  'round-shared:回甲原工号',
);
group('replace', exit, 'round-exit:永久失权替代后批准');
group('withdraw-replace', exit, 'round-exit:永久失权替代后撤回');
group('overdue', '', 'round-access:逾期切回');
group('cross', exit, 'round-exit:跨日取消');
for (const key of ['cut', 'cut-return', 'cut-withdraw'])
  group(key, exit, 'round-shared:截止后首次');
group(
  'restore',
  second,
  'rehire:返聘全程 发给原账号',
  'round-shared:未送审时恢复甲|恢复后不能|本人重新确认',
);
for (const reason of ['salary', 'dispute'])
  group(reason, exit, 'round-exit:暂缓和即时清除|清除重扫');
group(
  'settle',
  exit + repair,
  'exit:离职发单|离职审批',
  'round-exit:截止后确认离职',
  'repair:P14 P72',
);
// 一项交接都没办就到了清除日，须暂缓并写明原因，不能照常清除。
group(
  'retain',
  exit + repair,
  'exit:离职发单|离职审批',
  'round-exit:截止后确认离职',
  'round-exit:未交接推进到清除日',
  'repair:P82 ',
);
group(
  'cancelled',
  branch + repair,
  'branches:分支确认未入职',
  'round-exit:取消原单 keep',
  'repair:P81 第30',
  'round-exit:取消原单 expired',
  'repair:P81 第31',
);

// 第 30 天开件失败时仍可另起同样原单验证第 31 天，不改变首轮结论。
group(
  'cancelled-late',
  branch + repair,
  'branches:分支确认未入职',
  'round-exit:取消原单 expired',
  'repair:P81 第31',
);

// 只保留外部工具路径与区域环境，场景开关必须全部在命令内声明。
function environment(name, flags) {
  const env = Object.fromEntries(
    Object.entries(process.env).filter(
      ([key]) => !key.startsWith('PER_') && !key.startsWith('PLAT_PER_OCR_'),
    ),
  );
  for (const flag of flags.split(' ').filter(Boolean)) {
    const [key, value = '1'] = flag.split('=');
    env[`PER_${key}`] = value;
  }
  return { ...env, PER_ROUND: name, TZ: 'UTC' };
}

// 逐一探测回环端口，真实服务仍采用严格绑定。
async function free(port) {
  const server = createServer();
  return new Promise((resolve) => {
    server.once('error', () => resolve(false));
    server.listen(port, '127.0.0.1', () => server.close(() => resolve(true)));
  });
}

// 未指定端口就从独立范围顺次挑选，严禁回退到共用服务。
async function ports() {
  const available = [];
  for (let port = 6870; port < 6900 && available.length < 3; port++)
    if (await free(port)) available.push(String(port));
  if (available.length !== 3) throw new Error('没有足够空闲端口');
  const [PER_DB_PORT, PER_API_PORT, PER_WEB_PORT] = available;
  return { PER_API_PORT, PER_DB_PORT, PER_WEB_PORT };
}

// 索引行来自实际报告，旧状态与本轮空白结果分列。
function checkIndex() {
  const index = readFileSync(new URL('复测索引.md', import.meta.url), 'utf8');
  const rows = index
    .split('\n')
    .filter((s) => /^\|P\d+\|/.test(s))
    .map((s) => s.split('|'));
  const expected = Array.from(
    { length: 123 },
    (_, i) => `P${String(i + 1).padStart(2, '0')}`,
  ).filter((x) => x !== 'P09');
  if (
    rows.some(
      (row) => row.length !== 10 || !row[5] || !row[6] || !row[7] || !row[8],
    )
  )
    throw new Error('缺步骤、证据、缺口或分组范围');
  if (rows.map((row) => row[1]).join(',') !== expected.join(','))
    throw new Error('122 个原号不符');
  for (const [status, n] of Object.entries({
    受阻: 2,
    失败: 21,
    通过: 19,
    部分: 80,
  })) {
    if (rows.filter((row) => row[3] === status).length !== n)
      throw new Error(`首轮计数不符 ${status}`);
  }
  for (const [, id, , status, groups] of rows) {
    if (status === '失败' && ['人工', '外部'].includes(groups))
      throw new Error(`缺回归入口 ${id}`);
    for (const key of groups.split(' '))
      if (!phases.has(key) && !['人工', '外部'].includes(key))
        throw new Error(`无此分组 ${id} ${key}`);
  }
}

// 仅收集标题，两种条件注册的测试分别读，不初始化数据库、服务或浏览器。
function collect(checks) {
  const env = environment(
    'collect',
    `CHECK_DAYS CHECK_ACCESS CHECKS=${checks}`,
  );
  const spec =
    checks === 'access'
      ? 'personnel-checks.spec.ts'
      : 'personnel-.*[.]spec[.]ts$';
  const run = spawnSync(
    'pnpm',
    ['exec', 'playwright', 'test', '--list', spec],
    { cwd, encoding: 'utf8', env },
  );
  if (run.status !== 0) throw new Error('标题收集失败');
  return run.stdout.split('\n').filter((line) => line.includes(' › '));
}

// 检查文件与正则组合，防止标题变更导致空跑，禁止误选已有竞态测试。
function checkStep(step, titles) {
  const [file, pattern = '.'] = step.split(':');
  const match = new RegExp(pattern, 'u');
  const found = titles.filter(
    (t) =>
      t.includes(`personnel-${file}.spec.ts:`) &&
      match.test(t.split(' › ').slice(1).join(' ')),
  );
  if (found.length === 0 || found.some((t) => /两人同时处理|并发|竞态/.test(t)))
    throw new Error(`请核对筛选 ${step}`);
  return found.length;
}

// 同一标题可在两个隔离数据组执行，命中次数不能算作用例数。
function audit() {
  const common = collect('1');
  const access = collect('access');
  let count = 0;
  for (const { flags, steps } of phases.values()) {
    for (const step of steps)
      count += checkStep(
        step,
        flags.includes('CHECKS=access') && step.startsWith('checks:')
          ? access
          : common,
      );
  }
  process.stdout.write(
    `122 条索引、${phases.size} 组、${count} 次标题命中，未执行页面。\n`,
  );
}

// 输出分组仅供核对，不启动浏览器，也不写验收结果。
async function main() {
  const [key, ...extra] = process.argv.slice(2);
  if (extra.length > 0) throw new Error('一次仅选择一个分组');
  checkIndex();
  if (key === '--check') return audit();
  if (key === '--list') {
    for (const [name, { flags, steps }] of phases)
      process.stdout.write(`${name} ${flags} → ${steps.join(' → ')}\n`);
    return;
  }
  const item = phases.get(key);
  if (!item) throw new Error('请先使用 --list 查看分组');
  const env = { ...environment(key, item.flags), ...(await ports()) };
  const result = spawnSync(
    'bash',
    ['e2e/personnel/run.sh', '--stages', ...item.steps],
    { cwd, env, stdio: 'inherit' },
  );
  process.exitCode = result.status ?? 1;
}
await main();
