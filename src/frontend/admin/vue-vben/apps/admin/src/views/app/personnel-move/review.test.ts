// 异动审批、接收只取本步骤允许的栏位。
import { expect, it, vi } from 'vitest';

import { registration } from '../personnel/approval/registry';
import { t } from './presentation';
import { comparisonRows, review } from './review';

// 对照表的列名来自异动页。币种和周期共用详情工资词条。
const language = vi.hoisted(() => ({ english: false }));
vi.mock('@vben/locales', async () => {
  const { default: english } = await import(
    '../../../locales/langs/en-US/personnelDetail.json'
  );
  const { default: detail } = await import(
    '../../../locales/langs/zh-CN/personnelDetail.json'
  );
  const { default: move } = await import(
    '../../../locales/langs/zh-CN/personnelMove.json'
  );
  const labels: Record<string, Record<string, string>> = {
    personnelDetail: detail,
    english,
    personnelMove: move,
  };
  return {
    $t: (key: string) => {
      const [page, name] = key.split('.');
      if (language.english && page === 'personnelDetail')
        return labels.english?.[name ?? ''] ?? key;
      return labels[page ?? '']?.[name ?? ''] ?? key;
    },
  };
});

const row = {
  kind: 'MOVE',
  caseId: '0001',
  revision: 2,
  version: '9007199254740999',
};

// 接收步骤仅有姓名、工号、日期、岗位，不能再查工资。
it('异动登记到当前工作台，接收只显示四项', async () => {
  expect(registration(row)?.route).toBe('PersonnelMove');
  const reply = {
    name: '示例',
    staffNo: '0018',
    date: '2027-01-01',
    position: '前厅',
  };
  const read = vi.fn().mockResolvedValue(reply);
  const pay = vi.fn();
  const result = await review(row, read, pay);
  expect(read).toHaveBeenCalledWith({
    caseId: '0001',
    revisionNo: '2',
    expectedVersion: row.version,
  });
  expect(result.reply).toEqual(reply);
  expect(pay).not.toHaveBeenCalled();
});

// 只有获准终审才能独立读前后金额，不从名册补回。
function salaryFixture() {
  const comparison = {
    payComparison: true,
    before: { company: '甲' },
    after: { company: '乙' },
  };
  const pay = vi.fn().mockResolvedValue({
    before: '018.50',
    after: '3600.00',
    unit: 'HOUR',
    currency: 'CNY',
    afterUnit: 'MONTH',
    afterCurrency: 'USD',
  });
  return { comparison, pay };
}
// 核对独立的前后工资单位。
it('按本单单独读取调薪对照，保留前后单位、币种及金额原文', async () => {
  const { comparison, pay } = salaryFixture();
  const data = await review(
    row,
    vi.fn().mockResolvedValue({ comparison }),
    pay,
  );
  expect(pay).toHaveBeenCalledWith({
    caseId: row.caseId,
    requestId: expect.any(String),
  });
  expect(comparisonRows(comparison, data.pay, t)).toEqual([
    { label: '公司', before: '甲', after: '乙' },
    { label: '工资金额', before: '018.50 元/小时', after: '3600.00 USD/月' },
  ]);
  expect(comparisonRows({}, data.pay, t)).toEqual([]);
});

// 缺工资明细不能确认已核对。
it('工资对照不完整时不允许批准', async () => {
  const read = vi
    .fn()
    .mockResolvedValue({ comparison: { payComparison: true } });
  await expect(
    review(row, read, vi.fn().mockResolvedValue({ before: '1' })),
  ).rejects.toThrow();
});

// 保留英文单位与原始金额的完整对照。
it('英文计薪单位和原始金额一起显示', async () => {
  const { comparison, pay } = salaryFixture();
  const data = await review(
    row,
    vi.fn().mockResolvedValue({ comparison }),
    pay,
  );
  language.english = true;
  try {
    expect(comparisonRows(comparison, data.pay, (k) => k)).toEqual([
      { label: 'company', before: '甲', after: '乙' },
      {
        label: 'salary',
        before: '018.50 CNY/hour',
        after: '3600.00 USD/month',
      },
    ]);
  } finally {
    language.english = false;
  }
});

// 同一个调动在经办及终审必须能核对免占依据。
it('劳务免占不丢原文和原因', () => {
  const after = { exemptReason: '按次结算' };
  expect(comparisonRows({ after }, undefined, (k) => k)).toContainEqual({
    label: 'exemptReason',
    before: undefined,
    after: '按次结算',
  });
});
// 冲突顺序由服务端给出，不把原始编号或其他单据的说明拼入页面。
it('逐单匹配冲突摘要，缺项保留拦截和业务提示', async () => {
  const { conflictMessages } = await import('./review');
  const data = {
    conflicts: ['25', '26', '27'],
    checks: {
      'conflict.25': '调薪 · 审批中',
      'conflict.27': '支援 · 待生效',
      'conflict.28': '无关',
    },
  };
  expect(conflictMessages(data, '在办单据冲突')).toEqual([
    '调薪 · 审批中',
    '在办单据冲突',
    '支援 · 待生效',
  ]);
});

// 本人范围只改已识别的异动授权默认名，不改名称、成员、对象或任何权限。
it('工作台按事项标识显示调动和支援执行权限', async () => {
  const { moveScopeName } = await import('./scope-name');
  expect(moveScopeName('per.term_execute', '异动term_execute')).toBe(
    'termExecute',
  );
  expect(
    moveScopeName('per.secondment_execute', '异动secondment_execute'),
  ).toBe('supportExecute');
  expect(moveScopeName('per.term_execute', '自定授权名')).toBeUndefined();
  expect(
    moveScopeName('other.term_execute', '异动term_execute'),
  ).toBeUndefined();
});
