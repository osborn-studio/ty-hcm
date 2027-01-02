// 审批面板先给要点或变化表，再给同意和退回，并分清没有权限与没有记录。
import type { Comparison } from '../comparison';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import CardPanel from '../card-panel.vue';
import ChangePanel from '../change-panel.vue';
import EntryPanel from '../entry-panel.vue';
import NamePanel from '../name-panel.vue';
import OldPanel from '../old-panel.vue';
import PairPanel from '../pair-panel.vue';
import { before, calls, global } from './panel-kit';

vi.mock('@vben/locales', async () => {
  const { $t } = await import('./panel-kit');
  return { $t };
});
vi.mock('#/api', async () => {
  const { api } = await import('./panel-kit');
  return api();
});
// 共用视图用真组件，只替换原件和原因框。
vi.mock('../../shared', async () => {
  const { shared } = await import('./panel-kit');
  return shared();
});
vi.mock('ant-design-vue', () => ({ notification: {} }));

const ticket = {
  caseId: '8',
  version: '1',
  revision: 1,
  actions: ['APPROVE', 'RETURN'],
  employeeName: '合成甲',
};
// 服务器按项授权返回的一份完整安排。
const arrangement = {
  date: '2027-02-01',
  salary: '6300.00',
  unit: '月',
  currency: '元',
  worksite: '合成路一号',
};
const names = { company: '合成公司', store: '一店', position: '厨师' };

beforeEach(() => vi.resetAllMocks());

// 读出入职单并等两个接口都回来。
async function entry(change: object, checks: object = {}, row: object = {}) {
  calls.verify.ReadEntryVerification.mockResolvedValue({
    employeeName: '合成甲',
    confirmation: '本人已提交',
    arrangement,
    names,
    ...change,
  });
  calls.approval.ReadPersonnelPageCompare.mockResolvedValue({
    comparison: { checks, cardCheck: '已核验', numberCheck: '可申请新工号' },
  });
  const view = mount(EntryPanel, {
    props: { row: { ...ticket, ...row } },
    global,
  });
  await flushPromises();
  return view;
}

// 读出变动单。
async function change(comparison: object, row: object = {}, pay?: object) {
  calls.approval.ReadPersonnelPageCompare.mockResolvedValue({
    name: '合成甲',
    comparison,
  });
  calls.move.ReadPersonnelMovePay.mockResolvedValue(pay);
  const view = mount(ChangePanel, {
    props: { row: { ...ticket, ...row }, zone: 'Asia/Shanghai' },
    global,
  });
  await flushPromises();
  return view;
}

// 第一块就是要点：谁、岗位、到岗日、工资和核验结果。
it('入职审批先给要点，同一项不重复出现', async () => {
  const view = await entry({}, { registration: '已核验' });
  const card = view.get('.os-card');
  for (const text of [
    '合成甲',
    '一店',
    '厨师',
    '2027-02-01',
    '6300.00 元/月',
    '可申请新工号',
  ])
    expect(card.text()).toContain(text);
  expect(card.text()).toMatch(/银行卡\s*已核验/);
  // 已核验用对勾，不靠颜色。
  expect(card.findAll('.os-status-good')).toHaveLength(2);
  expect(before(view.text(), '入职要点', '用工安排和工资')).toBe(true);
  expect(before(view.text(), '核对结果', '其他安排')).toBe(true);
  expect(view.text().split('6300.00 元/月')).toHaveLength(2);
  expect(view.text().split('本人已提交')).toHaveLength(2);
});

// 有权看工资时一定带计薪单位，少了就是没有权限。
it('工资和门店没有权限时写明，有权限没填写没有记录', async () => {
  const denied = await entry({ arrangement: { date: '2027-02-01' } });
  expect(denied.get('.os-card').text()).toMatch(/工资金额\s*没有权限查看/);
  expect(denied.get('.os-card').text()).toMatch(/门店\s*没有权限查看/);
  // 待办列表已经给出门店和岗位时照列表写，不能说没有权限。
  const listed = await entry(
    {
      arrangement: { salary: '6300.00', unit: '月', currency: '元' },
      names: {},
    },
    {},
    { storeName: '二店', positionName: '店员', effectiveOn: '2027-02-02' },
  );
  const text = listed.get('.os-card').text();
  for (const value of ['二店', '店员', '2027-02-02', '6300.00 元/月'])
    expect(text).toContain(value);
  expect(text).not.toContain('没有权限查看');
  // 其他安排一项都没有时，不留空标题。
  expect(listed.text()).not.toContain('其他安排');
  const blank = { ...arrangement, salary: undefined };
  const empty = await entry({ arrangement: blank });
  expect(empty.get('.os-card').text()).toMatch(/工资金额\s*没有记录/);
  // 整份安排都没有返回时分不清原因，保持不显示。
  const none = await entry({ arrangement: undefined, names: undefined });
  expect(none.text()).not.toContain('工资金额');
  expect(none.text()).not.toContain('没有权限查看');
});

// 上次退回后改过什么，放在最前面。
it('重新提交的单据先说明和上次哪里不同', async () => {
  const view = await change({
    changedFields: ['store', 'position'],
    before: { store: '一店' },
    after: { store: '二店' },
  });
  expect(view.get('.os-notice').text()).toBe('与上次提交不同：门店、岗位');
  expect(before(view.text(), '与上次提交不同', '变动前后')).toBe(true);
});

// 没有变的项目另外列，不混在变化表里。
it('变动审批先给变化表，只放真正要改的项目', async () => {
  const view = await change({
    before: { company: '合成公司', store: '一店', position: '厨师' },
    after: { company: '合成公司', store: '二店', position: '厨师' },
    reason: '门店缺人',
    posts: [{ store: '二店', change: 'ADD' }],
  });
  const rows = view.findAll('tbody th[scope=row]').map((row) => row.text());
  expect(rows).toEqual(['门店']);
  const text = view.text();
  expect(before(text, '变动前后', '不变的')).toBe(true);
  expect(before(text, '不变的', '门店缺人')).toBe(true);
  expect(before(text, '门店缺人', '编制')).toBe(true);
});

// 两家店的资料权限可能不同，只有一侧少了这一项就是那一侧没有权限。
it('调入店没有权限的项目写没有权限查看', async () => {
  const view = await change({
    before: { store: '一店', payGroup: '甲组' },
    after: { store: '二店' },
  });
  expect(view.get('table').text()).toMatch(/工资组\s*甲组\s*没有权限查看/);
  // 有这一项但没有值，是没有记录。
  const blank = await change({
    before: { store: '一店', department: '' },
    after: { store: '二店', department: '后厨' },
  });
  expect(blank.get('table').text()).toMatch(/部门\s*没有记录\s*后厨/);
});

// 工资两边没有读全时不开放同意，要说明原因。
it('工资只读到一边时写明不能同意', async () => {
  const pay = { after: '7000.00', afterCurrency: '元', afterUnit: '月' };
  const view = await change({ payComparison: true }, {}, pay);
  expect(view.emitted('ready')?.at(-1)).toEqual([false]);
  expect(view.text()).toContain('工资没有读全，暂时不能同意');
});

// 读出原卡时用变化表，读不到时不猜原因。
it('换卡审批给出原卡和新卡的变化', async () => {
  calls.roster.ListCardReviews.mockResolvedValue({
    items: [
      {
        reviewId: '5',
        generation: 2,
        recognitionHints: { CARD_BANK: 'MATCH', CARD_NUMBER: 'DIFFERENCE' },
      },
    ],
  });
  const row = { ...ticket, resultRef: '5', generation: 2 };
  const card = { bank: '合成新银行', number: '0002' };
  calls.roster.ReadCardPhoto.mockResolvedValue(card);
  const view = mount(CardPanel, { props: { row }, global });
  await flushPromises();
  // 替身点一下相当于原件展示并取回卡号。
  await view.get('figure').trigger('click');
  await flushPromises();
  expect(view.find('table').exists()).toBe(false);
  expect(view.text()).toContain('合成新银行');
  calls.roster.ReadCardPhoto.mockResolvedValue({
    ...card,
    oldBank: '合成旧银行',
    oldNumber: '0001',
  });
  await view.get('figure').trigger('click');
  await flushPromises();
  expect(view.get('table').text()).toMatch(/合成旧银行\s*合成新银行/);
  expect(before(view.text(), '合成旧银行', '新银行卡照片')).toBe(true);
  expect(view.get('.os-status-bad').text()).toBe('不一致');
  expect(view.get('.os-status-good').text()).toBe('一致');
});

// 两边各自的资料在前，结论和说明在后。
it('同名核对先列两边资料，再选结论', async () => {
  calls.approval.GetNameTask.mockResolvedValue({
    subjectFields: { name: '合成同名' },
    candidateFields: { name: '合成同名', staffNo: '0009' },
    roster: { history: [{ validFrom: '2025-01-01' }] },
    documentRequired: true,
  });
  const row = { ...ticket, actions: ['REVIEW_NAME'] };
  const view = mount(NamePanel, { props: { row }, global });
  await flushPromises();
  const text = view.text();
  expect(before(text, '新入职的员工', '已有的员工')).toBe(true);
  expect(before(text, '已有的员工', '核对结论')).toBe(true);
  expect(text).toContain('已有员工的任职日期');
  // 说明框有看得见的名称，不只靠占位文字。
  const label = view.get('textarea').element.closest('label');
  expect(label?.textContent).toContain('核对说明');
  expect(view.get('footer').text()).toContain('确定');
});

// 资料和证明在前，逐项核实在后。
it('原工号核实先给要核实的资料，再逐项勾选', async () => {
  calls.entry.ListOldStaff.mockResolvedValue({
    items: [{ revisionId: '5', version: '1', name: '合成甲', number: '0001' }],
  });
  const row = { ...ticket, resultRef: '5', actions: ['OLD_STAFF'] };
  const view = mount(OldPanel, { props: { row }, global });
  await flushPromises();
  expect(view.get('.os-card').text()).toContain('0001');
  expect(before(view.text(), '0001', '原工号证明')).toBe(true);
  expect(before(view.text(), '原工号证明', '逐项核实')).toBe(true);
});

// 两份档案各一块，保留的工号单独列出名称。
it('合并核对先说结果，再分两份档案核实', async () => {
  calls.roster.InspectPersonnelRecordPair.mockResolvedValue({ basis: '1' });
  const pair = {
    fromArchive: { name: '合成归档乙', jobs: [{ company: '合成公司' }] },
    toArchive: { name: '合成归档甲' },
    companies: [{ company: '合成公司', staffNumber: '0001' }],
  };
  const view = mount(PairPanel, {
    props: {
      row: { ...ticket, revisionId: '3' },
      detail: { selected: 'TO', pair } as unknown as Comparison,
    },
    global,
  });
  await flushPromises();
  const text = view.text();
  expect(before(text, '合并后的影响', '转出档案')).toBe(true);
  expect(before(text, '各公司保留的工号', '转出档案')).toBe(true);
  expect(view.findAll('.os-card')).toHaveLength(2);
});
