// 使用实际语言包校对正文术语，不直接展示未知服务值。
import { expect, it, vi } from 'vitest';

import en from '../../../locales/langs/en-US/personnel.json';
import zh from '../../../locales/langs/zh-CN/personnel.json';
import { personnelLabel, personnelTone } from '../personnel-labels';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => Reflect.get(zh, key.slice(10)),
}));

// 同一值按不同字段显示，用工身份与异动事项分开。
it.each([
  ['progress', 'FILL', '待填写'],
  ['progress', '已入职', '已入职'],
  ['matter', 'ENTRY', '员工入职'],
  ['move', 'PROBATION', '转正'],
  ['status', 'PROBATION', '试用期'],
  // 兼职在用工类型和异动中含义不同。
  ['relation', 'PART_TIME', '兼职工'],
  ['move', 'PART_TIME', '增加兼岗'],
  ['exitReason', 'DISMISSAL', '公司辞退'],
  ['exitReason', 'CONTRACT_END', '合同到期'],
  ['item', 'PAY', '工资结清'],
  ['item', 'SETTLEMENT', '工资结清'],
  ['handover', 'CLOSED', '已完成'],
  ['progress', 'CHECKING', '正在核对结果'],
] as const)('%s 的 %s 使用正文名称', (group, value, label) => {
  expect(personnelLabel(group, value)).toBe(label);
});

// 缺少翻译时记录分类，不把姓名、原值或标识写进日志。
it('未知值降级，英文与中文一一对应', () => {
  const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  expect(personnelLabel('matter', '虚构敏感内容')).toBe('名称未设置');
  expect(warn).toHaveBeenCalledOnce();
  expect(JSON.stringify(warn.mock.calls)).not.toContain('虚构敏感内容');
  warn.mockRestore();
  expect(Object.keys(zh).sort()).toEqual(Object.keys(en).sort());
  expect(personnelTone('progress', '已入职')).toBe('green');
  expect(personnelTone('progress', '审批中')).toBe('blue');
});

// 紫色只表示 AI 提出或办理的内容，人事进度不能占用。
it('人事标签不使用 AI 专用的紫色', () => {
  for (const value of ['ARRIVAL', 'ENTERED', 'PENDING', 'VERIFY'])
    expect(personnelTone('progress', value)).not.toBe('purple');
  expect(personnelTone('progress', 'ARRIVAL')).toBe('geekblue');
});

// 对照接口的事件动作与发起人的可见范围分别核验。
it.each([
  'SUSPEND',
  'BLOCK',
  'RESTORE',
  'DISPATCH',
  'CHECK',
  'EXCEPTION_RETURN',
  'RESCHEDULE',
  'CANCEL_EXIT',
  'RESTORE_EXIT',
  'RESCHEDULE_EXIT',
])('办理记录翻译 %s', (action) => {
  const text = personnelLabel('action', action);
  expect(text).toMatch(/[\u4E00-\u9FFF]/);
  expect(text).not.toBe('名称未设置');
});
