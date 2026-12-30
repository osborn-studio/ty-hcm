// 事项 56 组装逐条工作表。只读修复记录与已批 PRD，不启动环境、不填通过结论。
import { readFileSync } from 'node:fs';
import process from 'node:process';

// 仅用 PRD 验收表的行，避免模块索引同号说明覆盖验收预期。
function rows(path, pattern) {
  const root = new URL('../../../../../../', import.meta.url);
  const lines = readFileSync(new URL(path, root), 'utf8').split(/\r?\n/);
  const records = new Map();
  for (const line of lines.filter((item) => pattern.test(item))) {
    const [id, ...values] = line
      .slice(1, -1)
      .split('|')
      .map((s) => s.trim());
    if (records.has(id)) throw new Error(`编号重复 ${id}`);
    records.set(id, values);
  }
  return records;
}

const cases = rows(
  'plans/747285/前端集中修复.md',
  /^\| P\d+ \| (?:通过|部分|失败|受阻) \|/,
);
const prd = rows(
  'docs/prd/modules/PER-员工与任职-prd.md',
  /^\| P\d+ \| (?:全模块|PER-\d\d|4\.11)/,
);

// 所有原号必须一一对应。P09 在薪酬验收，不得挪动其他用例编号。
function checkNumbers() {
  prd.delete('P09');
  if (cases.size !== 122 || prd.size !== 122)
    throw new Error('请核对原号总数和验收表格式');
  for (const key of cases.keys()) {
    if (!prd.has(key)) throw new Error(`缺少验收预期 ${key}`);
  }
}
checkNumbers();

// 命令行可以指定多个原号，仍按修复表的固定顺序输出。未知编号不静默跳过。
const selected = new Set(process.argv.slice(2));
for (const key of selected)
  if (!cases.has(key)) throw new Error(`不在本模块验收范围 ${key}`);
for (const [key, [previous, pack, owner, condition]] of cases) {
  if (selected.size > 0 && !selected.has(key)) continue;
  const [, ...expectation] = prd.get(key);
  process.stdout.write(
    `### ${key} · ${pack} · ${owner}（上轮${previous}）\n\n${condition}\n\n${expectation.join('|')}\n\n- 本轮待验\n- 角色与操作\n- 预期与实际\n- 证据与未验分支\n\n`,
  );
}
