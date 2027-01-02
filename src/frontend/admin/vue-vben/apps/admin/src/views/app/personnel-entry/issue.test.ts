// 图 11、12 的发单检查，输入均为虚构岗位和账号。
import { expect, it } from 'vitest';

import {
  canExempt,
  checkTerms,
  groupUnit,
  hasShortage,
  issueContent,
  issueFailure,
  loginHint,
  supervisors,
} from './issue';

// 编制用尽的岗位仍能发单，候选顺序不得变成默认选择。
const post = {
  position: '岗位甲',
  free: 0,
  suggested: ['002', '003'],
  candidates: ['003', '004'],
};
const group = { group: '工资甲', unit: 'MONTH', currency: 'CNY' };
const data = {
  company: '公司甲',
  store: '0009',
  start: '2027-01-01',
  position: '岗位甲',
  employment: 'FULL_TIME',
  supervisor: '003',
  noProbation: true,
  seat: 'COUNT',
  payGroup: '工资甲',
  amount: '5000.10',
};

// 用工类型和岗位都符合才允许免占。
it('不占编制仅适用获准的劳务并要求原因', () => {
  const exempt = { ...post, canExempt: true };
  const terms = {
    ...data,
    employment: 'LABOR',
    seat: 'EXEMPT',
    exemptReason: '  ',
  };
  expect(canExempt(data, exempt)).toBe(false);
  expect(canExempt(terms, post)).toBe(false);
  expect(canExempt(terms, exempt)).toBe(true);
  expect(checkTerms(terms, exempt, group)).toContain('exemptReason');
  expect(
    checkTerms({ ...terms, exemptReason: '临时劳务' }, exempt, group),
  ).toEqual([]);
  expect(checkTerms(terms, post)).toContain('seat');
});

// 试用期按公司业务日期比较。
it('全职试用期与免试用二选一，结束不能早于入职', () => {
  const trial = { ...data, noProbation: false };
  expect(checkTerms(trial, post, group)).toContain('probationEnd');
  expect(
    checkTerms({ ...data, probationEnd: data.start }, post, group),
  ).toContain('probationEnd');
  expect(
    checkTerms({ ...trial, probationEnd: '2026-12-31' }, post, group),
  ).toContain('probationEnd');
  expect(
    checkTerms({ ...trial, probationEnd: data.start }, post, group),
  ).toEqual([]);
  expect(
    checkTerms({ ...trial, employment: 'PART_TIME' }, post, group),
  ).toEqual([]);
});

// 金额不允许舍入、负数、零或超出上限。
it.each(['0', '0.00', '-0.1', '1.111', '1000000000', '1e5'])(
  '工资金额 %s 不能发出',
  (amount) => {
    expect(checkTerms({ ...data, amount }, post, group)).toContain('amount');
  },
);

// 工资组单位来自获权资料。
it('金额接受边界，换组切换单位，缺单位不得发出', () => {
  expect(groupUnit(group)).toBe('month');
  expect(groupUnit({ ...group, unit: 'HOUR' })).toBe('hour');
  expect(checkTerms({ ...data, amount: '0.01' }, post, group)).toEqual([]);
  expect(checkTerms({ ...data, amount: '999999999.99' }, post, group)).toEqual(
    [],
  );
  expect(checkTerms(data, post, { ...group, unit: '' })).toContain('payGroup');
});

// 多个上级要显式选择，手选也要在获权候选中。
it('上级合并建议人选和可手选人员，不代选', () => {
  expect(supervisors(post)).toEqual(['002', '003', '004']);
  expect(checkTerms({ ...data, supervisor: '' }, post, group)).toContain(
    'supervisor',
  );
  expect(checkTerms({ ...data, supervisor: '001' }, post, group)).toContain(
    'supervisor',
  );
  expect(checkTerms({ ...data, supervisor: '004' }, post, group)).toEqual([]);
});

// 缺额为提示，不是提交发起的硬限制。
it('没有空缺仍可发单，显示不能送审提示', () => {
  expect(hasShortage(data, post)).toBe(true);
  expect(hasShortage({ ...data, seat: 'EXEMPT' }, post)).toBe(false);
  expect(checkTerms(data, post, group)).toEqual([]);
});

// 保存整稿只保留契约字段，隐去无关的代录说明。
it('草稿只填公司和门店可存，姓名和金额原样保留，不传界面状态', () => {
  const draft = JSON.stringify(issueContent({ company: '甲', store: '0009' }));
  expect(draft).toBe(
    JSON.stringify({ terms: { company: '甲', store: '0009' } }),
  );
  const full = issueContent({
    ...data,
    name: '小乔',
    mode: 'SELF',
    proxyDetail: '旧理由',
  });
  expect(full.name).toBe('小乔');
  expect(full.terms?.amount).toBe('5000.10');
  expect(full.proxyDetail).toBeUndefined();
});

// 严格读取授权提示，绝不把未知异常原文交给页面。
it('有权看原单时保留长编号，范围外只能联系 HR', () => {
  expect(
    issueFailure({
      code: 409,
      reason: 'PER_CONFLICT',
      message: '该员工在本公司已有在办入职单 90071992547409999，请先核对原单。',
    }),
  ).toEqual({ hint: 'duplicate', caseId: '90071992547409999' });
  expect(
    issueFailure({
      code: 409,
      reason: 'PER_CONFLICT',
      message: '请联系有权限的 HR 办理',
    }),
  ).toEqual({
    hint: 'contact',
  });
  expect(issueFailure({ code: 409, message: '非业务提示 2345' })).toEqual({
    hint: 'conflict',
  });
});

// 名单是本人送交的才写明在等谁，不带单号，也不说明是哪家公司。
it('员工还在本人送交的名单里时提示先等核对', () => {
  const message =
    '该员工在你送交的在职名单里，还在等另一位 HR 核对。核对有结果后再发起入职。';
  expect(issueFailure({ code: 409, reason: 'PER_CONFLICT', message })).toEqual({
    hint: 'openingWait',
  });
});

// 登录名冲突与公司错误分别处理。
it('登录名占用提示更换，已有和新开账号分开，换公司须取消原单', () => {
  expect(loginHint('TAKEN')).toBe('taken');
  expect(loginHint('DISABLED')).toBe('disabled');
  expect(loginHint('NONE')).toBe('activate');
  expect(loginHint('EXISTING')).toBe('existing');
  expect(issueFailure({ code: 409, reason: 'PER_LOGIN_CONFLICT' })).toEqual({
    hint: 'taken',
  });
  expect(
    issueFailure({ code: 409, reason: 'PER_ENTRY_COMPANY_CHANGE' }),
  ).toEqual({ hint: 'companyLocked' });
});

// 只读公司的获权店铺关系，不能拼接其他公司门店。
it('目录去重并保留门店号文本，上级按任职显示姓名和岗位', async () => {
  const { directoryChoices, managerChoices } = await import('./scopes');
  const pair = {
    company: '002',
    companyName: '示例公司',
    store: '007',
    storeName: '甲店',
  };
  expect(
    directoryChoices([
      pair,
      pair,
      { ...pair, store: '008', storeName: '乙店' },
    ]),
  ).toEqual({
    companies: [{ value: '002', label: '示例公司' }],
    stores: [
      { company: '002', value: '007', label: '甲店' },
      { company: '002', value: '008', label: '乙店' },
    ],
  });
  expect(
    managerChoices([
      { key: '0002', name: '小乔', positionName: '店长' },
      { key: '0003' },
    ]),
  ).toEqual([{ value: '0002', label: '小乔（店长）' }]);
});

// 选择具体门店前仅显示共同可填项，换店不沿用原公司的工资范围。
it('切换公司和门店时只接受对应的可填范围', async () => {
  const { scopeFields } = await import('./scopes');
  const first = {
    company: '甲',
    value: '01',
    label: '甲店',
    allowed: ['company', 'store', 'start', 'amount'],
  };
  const second = {
    company: '乙',
    value: '01',
    label: '乙店',
    allowed: ['company', 'store', 'start', 'name'],
  };
  const stores = [first, second];
  expect(scopeFields(stores, {})).toEqual(['company', 'store', 'start']);
  expect(scopeFields(stores, { company: '甲', store: '01' })).toEqual(
    first.allowed,
  );
  expect(scopeFields(stores, { company: '乙', store: '01' })).toEqual(
    second.allowed,
  );
  expect(scopeFields(stores, { company: '乙', store: '02' })).toEqual([]);
  expect(scopeFields([], {})).toEqual([]);
});
