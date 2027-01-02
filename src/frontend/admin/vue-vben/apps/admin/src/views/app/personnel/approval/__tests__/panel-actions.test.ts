// 抽屉底部只有同意和退回，同意是唯一主按钮，退回先写理由，批准后不提供撤回。
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import DecisionBar from '../decision-bar.vue';
import DeskDrawer from '../desk-drawer.vue';
import OpeningPanel from '../opening-panel.vue';
import ReviewActions from '../review-actions.vue';
import { $t, before, calls, global } from './panel-kit';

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
// 抽屉外壳始终展开，只看里面的内容。
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    { template: '<div><slot /></div>' },
    { close: vi.fn(), open: vi.fn() },
  ],
}));

const row = {
  caseId: '8',
  version: '1',
  revision: 1,
  title: '员工离职',
  kind: 'EXIT',
  actions: ['APPROVE', 'RETURN'],
  submitter: '合成经办',
  submittedAt: '2027-01-01T01:00:00Z',
};

beforeEach(() => vi.resetAllMocks());

// 底部操作条的全部按钮文字。
const buttons = (view: { findAll: (css: string) => { text(): string }[] }) =>
  view.findAll('footer button').map((item) => item.text());

// 资料没看完时没有同意按钮，要告诉审批人为什么。
it('没核对完先说明原因，核对完出现唯一的主按钮', async () => {
  const props = { ready: false, row, tab: 'pending' as const };
  const view = mount(DecisionBar, { props, global });
  expect(buttons(view)).toEqual(['退回']);
  expect(view.get('footer').text()).toContain('核对完才能同意');
  await view.setProps({ ready: true });
  expect(buttons(view)).toEqual(['退回', '同意']);
  expect(view.get('footer').text()).not.toContain('核对完才能');
  expect(view.findAll('footer .main').map((item) => item.text())).toEqual([
    '同意',
  ]);
  // 红色只留给出错和逾期，退回是普通按钮。
  expect(view.find('footer .danger').exists()).toBe(false);
  expect(view.get('.confirm').attributes('data-title')).toBe(
    '确认同意这张单据？',
  );
});

// 退回一定先打开原因框，写清退回后会怎样。
it('退回先写原因，接收店用自己的说法', async () => {
  const props = { ready: true, row, tab: 'pending' as const };
  const view = mount(DecisionBar, { props, global });
  await view.findAll('footer button')[0]?.trigger('click');
  expect(view.get('[role=dialog]').text()).toContain('退回原因');
  expect(view.get('[role=dialog]').text()).toContain('退回后由经办人处理');
  const receive = { ...row, requiredAction: '确认接收' };
  await view.setProps({ row: receive });
  expect(buttons(view)).toEqual(['不接收', '确认接收']);
});

// 独立核对同样先写原因，原工号的接口不收原因，只做二次确认。
it('独立核对的退回有原因框，原工号退回只做确认', async () => {
  const props = {
    action: 'CONFIRM',
    ready: false,
    lookup: vi.fn(),
    submit: vi.fn(),
  };
  const view = mount(ReviewActions, { props, global });
  expect(view.find('footer .danger').exists()).toBe(false);
  expect(view.get('footer').text()).toContain('核对完才能确定');
  await view.findAll('footer button')[0]?.trigger('click');
  expect(view.get('[role=dialog]').text()).toContain('退回原因');
  const direct = mount(ReviewActions, {
    props: { ...props, directReturn: true },
    global,
  });
  expect(direct.get('.confirm').attributes('data-title')).toBe(
    '确认退回经办人补充资料？',
  );
});

// 抽屉里先有单据和变化，最后才是操作；已办的单据没有撤回。
it('抽屉先给内容再给操作，已办后没有撤回批准', async () => {
  calls.approval.ReadPersonnelPageCompare.mockResolvedValue({
    name: '合成甲',
    comparison: { after: { lastDay: '2027-01-31' } },
  });
  const props = { tab: 'pending' as const, zone: 'Asia/Shanghai' };
  const view = mount(DeskDrawer, { props, global });
  (view.vm as unknown as { open: (row: object) => void }).open(row);
  await vi.dynamicImportSettled();
  await flushPromises();
  expect(view.get('header h2').text()).toBe('员工离职');
  expect(before(view.text(), '2027-01-31', '退回')).toBe(true);
  // 已办只看结果，不提供收回批准的入口。
  const handled = mount(DeskDrawer, {
    props: { ...props, tab: 'handled' as const },
    global,
  });
  (handled.vm as unknown as { open: (row: object) => void }).open({
    ...row,
    decision: '同意',
  });
  await flushPromises();
  expect(handled.text()).toContain('同意');
  expect(handled.findAll('button')).toHaveLength(0);
});

// 整组名单：手机上靠列名读懂每一格，退回必须写原因。
it('名单每格带列名，有问题必须写原因才能提交', async () => {
  calls.roster.ListOpening.mockResolvedValue({
    total: 1,
    items: [{ batchKey: '1', title: '一月名单', people: 1 }],
  });
  calls.roster.DetailOpening.mockResolvedValue({
    total: 1,
    items: [
      {
        groupId: '7',
        snapshot: '1',
        sameName: true,
        rows: [{ fields: { name: '合成甲', staffNo: '0001' } }],
      },
    ],
  });
  const view = mount(OpeningPanel, {
    props: { row: { openingObjects: ['1'] }, zone: 'Asia/Shanghai' },
    global,
  });
  await flushPromises();
  expect(view.get('ul li').text()).toContain('一月名单');
  await view.get('ul button').trigger('click');
  await flushPromises();
  const cells = view.findAll('tbody td[data-label]');
  expect(cells.map((cell) => cell.attributes('data-label'))).toEqual([
    '员工',
    '工号',
  ]);
  expect(view.get('.os-status').text()).toContain('待核对');
  expect(view.text()).toContain('同名，请核实');
  // 选有问题后，没写原因不能提交。
  const submit = () => view.get('.confirm button').attributes('disabled');
  await view.get('input[value=RETURN]').trigger('change');
  expect(submit()).toBeDefined();
  await view.get('textarea').setValue('工号不对');
  expect(submit()).toBeUndefined();
});

// 面板统一用公共组件，不再用组件库的颜色标签、提醒条和说明表。
it('审批面板不用组件库的标签、提醒条、说明表和写死的颜色', () => {
  const root = resolve(import.meta.dirname, '..');
  const files = readdirSync(root).filter(
    (name) => name.endsWith('.vue') && name !== 'desk-list.vue',
  );
  for (const name of files) {
    const code = readFileSync(resolve(root, name), 'utf8');
    expect(code, name).not.toMatch(
      /a-(?:alert|descriptions|list|tag)\b|(?:bg|border|text)-(?:border|card|muted)|#[\da-f]{3,6}\b|\bdanger\b/,
    );
  }
  expect($t('osEntry.approval.points')).toBe('入职要点');
});
