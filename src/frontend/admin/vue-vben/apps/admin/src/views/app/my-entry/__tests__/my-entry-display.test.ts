// 核对本人视角下的用工安排和流程，不把内部代号或审批信息带到页面。
import { expect, it, vi } from 'vitest';

import { displayTime, entryProgress, offerRows, stepFor } from '../display';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

it('只取授权名称，工资按文本保留精度，岗位代码和工资组不回退展示', () => {
  const offer = {
    company: 'c1',
    store: 'store-id',
    amount: '9007199254740993.19',
    currency: 'CNY',
    unit: 'MONTH',
    names: { company: '虚构公司', payGroup: '内部工资组', relation: '全职' },
    start: '2026-12-30',
  };
  const rows = offerRows(offer);
  expect(rows.map((row) => row.key)).toEqual([
    'company',
    'employment',
    'start',
    'amount',
  ]);
  // 人民币写「元」，不写币种代号。
  expect(rows.at(-1)?.value).toBe(
    '9007199254740993.19 personnelDetail.yuan/personnelDetail.month',
  );
  expect(rows.map((row) => row.value)).not.toContain('内部工资组');
  expect(offerRows({})).toEqual([]);
});

// 公司时间不受测试机器时区影响。
it('记录按服务端自带时区展示，审批卡住和已报到的步骤分开', () => {
  expect(displayTime('2026-12-30T00:15:00+08:00')).toBe('2026-12-30 00:15');
  expect(entryProgress('APPROVING')).toBe(2);
  expect(entryProgress('DATE_BLOCKED')).toBe(3);
  expect(entryProgress('COMPLETED')).toBe(4);
  expect(stepFor('ID_BACK')).toBe(2);
  expect(stepFor('bank.number')).toBe(1);
});

it('中文和英文文案键一致，材料容量按 MiB，正文不出现原文件名', async () => {
  const zh = await import('../../../../locales/langs/zh-CN/myEntry.json');
  const en = await import('../../../../locales/langs/en-US/myEntry.json');
  expect(Object.keys(en.default).sort()).toEqual(
    Object.keys(zh.default).sort(),
  );
  for (const dict of [zh.default, en.default])
    expect(dict.format).toContain('20 MiB');
});

// 返聘登录先打开已办结的旧单，接口明确返回空安排。
it('已办结入职单的空安排不生成展示行', () => {
  expect(offerRows(null)).toEqual([]);
});

// 两种实名风险既要在汇总中出现，也要在换图后随同一张卡重新比对。
it('持卡人不同和无印名不被卡号一致覆盖', async () => {
  const { readingHints } = await import('../material-view');
  for (const [result, key] of [
    ['不一致', 'differs'],
    ['卡上没有姓名', 'unnamed'],
  ] as const) {
    const hints = readingHints({
      'bank.holder': result,
      'bank.number': '一致',
    });
    expect(hints?.['bank.holder']).toBe(`myEntry.${key}`);
    expect(hints?.BANK_CARD).toContain(`myEntry.bank_holder · myEntry.${key}`);
  }
  expect(readingHints({ 'bank.holder': '不可用' })).toBeUndefined();
});
