// 图 44 核对后端授权返回的异动名称、取消意见和风险明细。
import type { Comparison } from '../personnel/approval/comparison';

import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import zh from '../../../locales/langs/zh-CN/personnelMove.json';
import Checks from './checks.vue';

// 只替换外围组件，实际挂载异动对照。
vi.mock('#/api', () => ({ personnelLabel: (_: string, v: string) => v }));
vi.mock('./presentation', () => ({
  t: (key: keyof typeof zh, values: { day?: string } = {}) =>
    zh[key].replace('{day}', values.day ?? ''),
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values: Record<string, string> = {}) =>
    [key, ...Object.values(values)].join(' '),
}));
vi.mock('../personnel/shared', () => ({
  PersonnelHistory: { template: '<i/>' },
}));

// 只提取用户看到的文本。
function render(detail: Comparison) {
  const app = createApp(Checks, { detail });
  const host = document.createElement('div');
  app.mount(host);
  const text = host.textContent;
  app.unmount();
  return text;
}

// 晋升的变动轴仍然是调动，复核使用单独返回的显示名称。
it('详情显示晋升和获准的取消原因，与变动原因分开', () => {
  const text = render({
    kind: 'TRANSFER',
    moveType: '晋升',
    reason: '可独立带班',
    cancelReason: '调动计划取消',
  });
  expect(text).toContain('晋升');
  expect(text).not.toContain('TRANSFER');
  expect(text).toContain('可独立带班');
  expect(text).toContain('取消原因');
  expect(text).toContain('调动计划取消');
  expect(render({})).not.toContain('取消原因');
});

// 在办单和锁定日期按原文逐条展示，工号核验与日期锁定独立。
it('授权摘要中的完整工号与全部锁定起止日逐字保留', () => {
  const periods = ['2027-01-01 至 2027-01-31', '2027-02-01 至 长期'];
  const text = render({
    conflicts: ['51', '52'],
    // 内部编号只用于对齐本次获权的摘要。
    checks: {
      'conflict.51': '调店 · 工号 000012 · 待生效',
      'conflict.52': '调薪 · 工号 9007199254740999 · 审批中',
    },
    lockCheck: '锁定期冲突',
    lockPeriods: periods,
  });
  expect(text).toContain('冲突单据');
  expect(text).toContain('000012');
  expect(text).toContain('9007199254740999');
  expect(text).toContain('锁定期间');
  for (const period of periods) expect(text).toContain(period);
});

// 空集合不能解释为其他检查也已通过。
it('冲突为空时不展示空栏或许诺送审通过', () => {
  const text = render({ conflicts: [], lockPeriods: [], lockCheck: '无冲突' });
  expect(text).not.toContain('冲突单据');
  expect(text).not.toContain('锁定期间');
  expect(text).not.toContain('可以提交');
});

// 缺摘要时保留阻断，不输出用于关联的技术编号或未命中内容。
it('未授权工号时只能显示冲突提示', () => {
  const text = render({
    conflicts: ['001'],
    checks: { 'conflict.002': '无关工号' },
  });
  expect(text).toContain(zh.conflictMissing);
  expect(text).not.toContain('001');
  expect(text).not.toContain('无关工号');
});

// 挂载后取变化表的每一行。
function table(detail: Comparison, day = '2027-01-08') {
  const app = createApp(Checks, { day, detail });
  const host = document.createElement('div');
  app.mount(host);
  const rows = [...host.querySelectorAll('tbody tr')].map((row) =>
    [...row.children].map((cell) => cell.textContent?.trim()),
  );
  const result = {
    keep: host.querySelector('tfoot')?.textContent,
    rows,
    text: host.textContent,
  };
  app.unmount();
  return result;
}

it('变化表只列会变的，最后一行写什么不变和旧记录保留', () => {
  const { keep, rows, text } = table({
    after: { company: '合成甲公司', position: '领班', store: '二店' },
    before: { company: '合成甲公司', position: '店员' },
    moveType: '调动',
  });
  expect(rows).toEqual([
    ['门店', 'os.none', '二店'],
    ['岗位', '店员', '领班'],
  ]);
  expect(keep).toContain('公司 合成甲公司');
  expect(keep).toContain('osMoves.change.keep');
  expect(text).toContain('从 2027-01-08 开始');
});

it('提前结束写到哪天为止，没返回类型时只写生效日期', () => {
  const ended = table({ moveType: '支援提前结束' });
  expect(ended.text).toContain('到 2027-01-08 为止');
  expect(table({}).text).toContain('生效日期 2027-01-08');
  // 没有对照就不画空表。
  expect(ended.keep).toBeUndefined();
});
