// 权限详情用真实中文词条核对：每条授权说清三件事，来源按角色分开，撤销和拒绝前先写影响。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import AccessDrawer from '../access-drawer.vue';
import DirectWarning from '../direct-warning.vue';

const api = vi.hoisted(() => ({
  ReadAccess: vi.fn(),
  ApplyDirect: vi.fn(),
  PreviewDirect: vi.fn(),
  Simulate: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
// 词条从正式文件取，缺词条时原样返回键名，断言会直接失败。
vi.mock('@vben/locales', async () => {
  const { messages } = await import('../messages');
  const { default: os } = await import(
    '../../../../locales/langs/zh-CN/os.json'
  );
  const { default: osAccess } = await import(
    '../../../../locales/langs/zh-CN/osAccess.json'
  );
  const words: Record<string, unknown> = { os, osAccess };
  // 逐级取词条，再把花括号里的名字换成传入的值。
  const $t = (key: string, args: Record<string, unknown> = {}) => {
    let value: unknown = words;
    for (const part of key.split('.'))
      value = (value as Record<string, unknown>)?.[part];
    return String(value ?? key).replaceAll(/\{(\w+)\}/gu, (_, name) =>
      String(args[name]),
    );
  };
  const local = messages['zh-CN'] as Record<string, string>;
  return { $t, useI18n: () => ({ t: (key: string) => local[key] ?? $t(key) }) };
});

// 一人两个角色，加上两条个人授权，其中一条是明确拒绝。
const until = '2099-12-31T10:00:00Z';
const item = {
  id: 'view',
  name: '查考勤',
  objects: [
    { id: 'A', name: '甲店' },
    { id: 'B', name: '乙店' },
  ],
};
const shared = { itemId: 'view', objectId: 'A', until };
const store = { ...shared, label: '店长', source: 'ROLE', sourceId: '4' };
const clerk = { ...shared, label: '排班员', source: 'ROLE', sourceId: '5' };
const own = { ...shared, label: '接口名', source: 'DIRECT', sourceId: '83' };
const allow = {
  ...shared,
  id: '83',
  version: '2',
  status: 'ACTIVE',
  effect: 'ALLOW',
  from: '2026-09-01T00:00:00Z',
  dateFrom: '2026-09-01',
  dateTo: '2026-09-30',
  reason: '临时代班',
  itemName: '查考勤',
  objectName: '甲店',
};
const deny = { ...allow, id: '84', effect: 'DENY', objectId: 'B', reason: '' };
const panel = {
  userId: 12,
  bookId: '6',
  guardVersion: '77',
  revision: 'g77',
  timeZone: 'Asia/Shanghai',
  catalog: { bookId: '6', items: [item], sourceVersion: '1' },
  current: [store, { ...store, objectId: 'B' }, clerk, own],
  direct: [allow, { ...deny, objectName: '乙店' }],
  cases: [],
};
beforeEach(() => {
  vi.resetAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('6');
  api.ReadAccess.mockResolvedValue(panel);
});
afterEach(() => bookEpoch.logout());

// 只替换传送容器，其余都用真实组件。
async function drawer(attachTo?: HTMLElement) {
  const view = mount(AccessDrawer, {
    attachTo,
    props: { actor: 8, row: { id: 12, status: 'NORMAL', realname: '李店长' } },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
  await flushPromises();
  return view;
}
type View = Awaited<ReturnType<typeof drawer>>;

// 按稳定键选中一项。
async function pick(view: View, id: string, value: string) {
  view
    .get(`[data-testid=${id}]`)
    .getComponent(Select)
    .vm.$emit('update:value', value);
  await view.vm.$nextTick();
}

it('当前授权按来源分开，看得出哪条来自哪个角色', async () => {
  const view = await drawer();
  const groups = view.findAll('[data-testid=access-origin-group]');
  expect(groups.map((group) => group.get('h4').text())).toEqual([
    '店长',
    '排班员',
    '个人直接授权',
  ]);
  expect(groups[0]?.text()).toContain('2 条');
  // 一个角色给两家店，两条都在这个角色下面。
  expect(groups[0]?.text()).toContain('甲店');
  expect(groups[0]?.text()).toContain('乙店');
  expect(groups[1]?.text()).not.toContain('乙店');
  view.unmount();
});

// 三件事缺一不可，截止时间保留原来的说明文字。
it('每条授权都写能做什么、能看谁、到什么时候', async () => {
  const view = await drawer();
  const lists = view.get('[data-testid=access-current]').findAll('dl');
  expect(lists).toHaveLength(4);
  for (const list of lists)
    expect(list.findAll('dt').map((term) => term.text())).toEqual([
      '能做什么',
      '能看谁',
      '到什么时候',
    ]);
  view.unmount();
});

it('个人授权记录保留期限、来源和理由，拒绝写在事项前面', async () => {
  const view = await drawer();
  const [first, second] = view.findAll('[data-testid=direct-record]');
  const text = first?.text() ?? '';
  for (const part of ['已生效', '临时代班', '个人直接授权', '2026-09-30'])
    expect(text).toContain(part);
  // 第二条是拒绝，不能被看成允许；没有理由时写明没有记录。
  expect(second?.get('dl').text()).toContain('明确拒绝 · 查考勤');
  expect(second?.text()).toContain('没有记录');
  expect(view.text()).not.toContain('—');
  view.unmount();
});

// 授权很多时办理区不能被推得太远，收起的内容仍能被读屏和查找找到。
it('同一来源超过五条时先看五条，其余收起，仍在页面里', async () => {
  const many = Array.from({ length: 7 }, (_, id) => ({
    ...own,
    sourceId: `${id}`,
  }));
  api.ReadAccess.mockResolvedValue({ ...panel, current: many });
  const view = await drawer();
  const groups = view.findAll('[data-testid=access-origin-group]');
  expect(groups).toHaveLength(1);
  expect(groups[0]?.findAll('dl')).toHaveLength(7);
  const rest = groups[0]?.get('details');
  expect(rest?.get('summary').text()).toBe('看其余 2 条');
  expect(rest?.findAll('dl')).toHaveLength(2);
  view.unmount();
});

// 收起来的只能是不能再办理的记录。
it('已经结束的授权收在一起，能撤销的始终露在外面', async () => {
  const gone = { ...allow, id: '90', status: 'REVOKED', revokedAt: until };
  api.ReadAccess.mockResolvedValue({ ...panel, direct: [gone, allow] });
  const view = await drawer();
  const ended = view.get('[data-testid=direct-ended]');
  expect(ended.get('summary').text()).toBe('已经结束的授权，1 条');
  expect(ended.findAll('[data-testid=direct-record]')).toHaveLength(1);
  expect(ended.find('[data-testid=direct-revoke]').exists()).toBe(false);
  expect(view.findAll('[data-testid=direct-revoke]')).toHaveLength(1);
  view.unmount();
});

// 焦点要真的落到页面上，所以挂到文档里测。
it('点撤销后焦点到要撤销的那条上，不用自己往下找', async () => {
  const host = document.createElement('div');
  document.body.append(host);
  const view = await drawer(host);
  await view.get('[data-testid=direct-revoke]').trigger('click');
  await flushPromises();
  expect(document.activeElement?.textContent).toBe('要撤销的授权');
  view.unmount();
  host.remove();
});

// 每条都有一个撤销按钮，只读「撤销」分不清。
it('撤销按钮有名字，读屏能分清撤销哪一条', async () => {
  const view = await drawer();
  const names = view
    .findAll('[data-testid=direct-revoke]')
    .map((button) => button.attributes('aria-label'));
  expect(names).toEqual(['撤销 查考勤 · 甲店', '撤销 查考勤 · 乙店']);
  view.unmount();
});

it('撤销允许前写清停掉什么、还剩哪些来源、之后不能撤回', async () => {
  const view = await drawer();
  await view.get('[data-testid=direct-revoke]').trigger('click');
  const warning = view.get('[data-testid=direct-warning]').text();
  expect(warning).toContain('不能再凭这条授权办理「查考勤」');
  expect(warning).toContain('店长（角色授权）、排班员（角色授权）');
  // 正在撤销的这条不能算作剩下的来源。
  expect(warning).not.toContain('个人直接授权');
  expect(warning).toContain('之后不能撤回');
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  view.unmount();
});

it('撤销拒绝前写清其他允许会重新起作用', async () => {
  const view = await drawer();
  await view.findAll('[data-testid=direct-revoke]')[1]?.trigger('click');
  const warning = view.get('[data-testid=direct-warning]').text();
  expect(warning).toContain('「查考勤」（乙店）的这条拒绝不再生效');
  expect(warning).toContain('其他来源给的允许会重新起作用');
  // 被拒绝挡住的来源不在有效授权里，不能写成没有其他来源。
  expect(warning).not.toContain('没有其他有效来源');
  expect(warning).toContain('之后不能撤回');
  view.unmount();
});

// 填了撤销时间就是预约，说法和立即撤销不同。
it('预约撤销写明只能提前', async () => {
  const view = await drawer();
  await view.get('[data-testid=direct-revoke]').trigger('click');
  await view.get('[data-testid=direct-revoke-at]').setValue('2090-02-03T06:00');
  expect(view.get('[data-testid=direct-warning]').text()).toContain(
    '只能把时间提前',
  );
  view.unmount();
});

// 拒绝以后可以再撤销，不能写成不能撤回。
it('明确拒绝前列出会一起失效的来源，且不写不能撤回', async () => {
  const view = await drawer();
  await pick(view, 'direct-action', 'DENY');
  await pick(view, 'direct-item', 'view');
  await pick(view, 'direct-object', 'A');
  const warning = view.get('[data-testid=direct-warning]').text();
  expect(warning).toContain('确认后它们都不起作用');
  expect(warning).toContain('店长（角色授权）、排班员（角色授权）');
  expect(warning).toContain('可以在这里撤销这条拒绝');
  expect(warning).not.toContain('不能撤回');
  view.unmount();
});

// 表单刚切到拒绝时，事项和范围还是空的。
it('还没选全事项和范围时，不提前断言有没有其他来源', () => {
  const warning = mount(DirectWarning, {
    props: {
      action: 'DENY',
      panel: panel as unknown as AccessPanel,
      target: { itemId: 'view' },
    },
  });
  expect(warning.text()).not.toContain('现在没有其他有效来源');
  expect(warning.text()).toContain('到期前可以在这里撤销');
  warning.unmount();
});

// 预览接口没有返回人数和在途事项。
it('确认前再写一次影响，没有人数时写没有记录，不写 0', async () => {
  api.PreviewDirect.mockResolvedValue({
    action: 'REVOKE',
    effect: 'ALLOW',
    itemName: '查考勤',
    objectName: '甲店',
    until,
  });
  const view = await drawer();
  await view.get('[data-testid=direct-revoke]').trigger('click');
  await view.get('[data-testid=direct-reason]').setValue('交接完成');
  await view.get('[data-testid=direct-preview]').trigger('click');
  await flushPromises();
  const impact = view.get('[data-testid=direct-impact]').text();
  expect(impact).toContain('之后不能撤回');
  expect(impact).toContain('交接完成');
  expect(impact).toMatch(/影响人数\s*没有记录/u);
  expect(view.get('[data-testid=direct-confirm]').text()).toBe('确认撤销授权');
  view.unmount();
});

// 空和失败都不能让人误以为没有权限。
it('没有有效授权和读取失败分开说，失败可以重新读取', async () => {
  api.ReadAccess.mockResolvedValueOnce({ ...panel, current: [], direct: [] });
  const empty = await drawer();
  expect(empty.text()).toContain('现在没有有效授权');
  empty.unmount();
  api.ReadAccess.mockRejectedValueOnce({ code: 500 });
  const failed = await drawer();
  expect(failed.text()).toContain('权限详情没有读取成功');
  expect(failed.find('[data-testid=access-current]').exists()).toBe(false);
  await failed.get('[role=alert] button').trigger('click');
  await flushPromises();
  expect(failed.find('[data-testid=access-current]').exists()).toBe(true);
  failed.unmount();
});

// 后端返回 403 时不给重试，只说明没有权限。
it('没有权限单独说明，不说成读取失败', async () => {
  api.ReadAccess.mockRejectedValueOnce({ code: 403 });
  const view = await drawer();
  expect(view.text()).toContain('当前无权操作或查看此账号的权限');
  expect(view.text()).not.toContain('没有读取成功');
  view.unmount();
});

// 先填一点内容，再刷新，才会出现提示。
it('放弃更改的提示来自词条，名字和按钮都能读出', async () => {
  const view = await drawer();
  await view.get('[data-testid=direct-reason]').setValue('还没写完');
  await view.get('[data-testid=access-refresh]').trigger('click');
  const box = view.get('dialog');
  expect(box.element.open).toBe(true);
  const title = box.attributes('aria-labelledby') ?? '';
  expect(box.get(`[id="${title}"]`).text()).toBe('这份授权还没有保存');
  expect(view.get('[data-testid=grant-continue]').text()).toBe('继续编辑');
  expect(view.get('[data-testid=grant-discard]').text()).toBe('放弃更改');
  view.unmount();
});
