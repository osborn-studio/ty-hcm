// 01-03 普通权限抽屉的模拟区整体不展示原始编码：无状态事项不显示状态，仅有编码的状态提示待核对。
import type {
  AccessPanel,
  TemplateItem,
} from '#/api/composables/enterprise-access';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import AccessDrawer from '../access-drawer.vue';

const api = vi.hoisted(() => ({
  ReadAccess: vi.fn(),
  ApplyDirect: vi.fn(),
  PreviewDirect: vi.fn(),
  Simulate: vi.fn(),
  UseAccess: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

// 形态取自后端受控目录与 accesscase.View()：资源、动作、类别、字段、流程和状态均为编码，只有事项和对象带展示名。
const item = {
  id: 'schedule.view',
  name: '查看排班',
  resource: 'schedule',
  action: 'view',
  fields: [{ name: 'wage', uses: ['masked'] }],
  flow: 'review',
  node: 'manager',
  states: ['STATELESS'],
  objects: [
    { id: 'river', name: '滨江店', kind: 'STORE', group: 'day' },
    { id: 'west', name: '西湖店', kind: 'STORE', group: '' },
  ],
} as TemplateItem;
// PRD v0.2 第 99 行列举的编码与内部号，连同目录中其余原值，均不进入普通展示。
const codes = [
  'STORE',
  'view',
  'STATELESS',
  'schedule',
  'river',
  'wage',
  'masked',
  'review',
  'manager',
];
// 后端对无状态事项回填 STATELESS；有状态案例的 state 是目录标识符（如 ready），不是展示名。
const stateless = {
  id: 'safe',
  itemId: 'schedule.view',
  objectId: 'river',
  title: '滨江店排班核对',
  day: '2026-09-01',
  state: 'STATELESS',
  download: false,
};
const stateful = {
  id: 'flow-case',
  itemId: 'schedule.view',
  objectId: 'west',
  title: '西湖店复核',
  day: '2026-09-02',
  state: 'ready',
  download: false,
};
// 当前契约不会产出可读状态；此项只锁定“可读值原样保留”的规则。
const readable = {
  id: 'named',
  itemId: 'schedule.view',
  objectId: 'river',
  title: '滨江店待审核对',
  day: '2026-09-03',
  state: '待审',
  download: false,
};
const panel = {
  userId: 12,
  bookId: '6',
  guardVersion: '77',
  revision: 'g77',
  timeZone: 'Asia/Shanghai',
  catalog: { bookId: '6', sourceVersion: 'v3', items: [item] },
  current: [],
  direct: [],
  cases: [stateless, stateful, readable],
} as AccessPanel;
const origin = {
  source: 'ROLE',
  sourceId: '4',
  label: '门店店长',
  itemId: 'schedule.view',
  objectId: 'river',
  until: '2099-12-31T10:00:00Z',
};
beforeEach(() => {
  vi.resetAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('6');
  api.ReadAccess.mockResolvedValue(panel);
  api.Simulate.mockResolvedValue({
    allowed: true,
    reason: 'ALLOWED',
    origin,
    at: '2026-09-01T00:00:00Z',
    auditId: 'audit-31',
    text: '禁止泄漏正文',
  });
});
afterEach(() => bookEpoch.logout());

// 在真实抽屉主体触发控件，仅替换传送容器。
async function drawer() {
  const view = mount(AccessDrawer, {
    props: { row: { id: 12, status: 'NORMAL', realname: '李店长' }, actor: 8 },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
  await flushPromises();
  return view;
}

// 选择器按核准 ID 触发，不能按可见标签构造权限。
async function pick(view: ReturnType<typeof mount>, id: string, value: string) {
  view
    .get(`[data-testid="${id}"]`)
    .getComponent(Select)
    .vm.$emit('update:value', value);
  await view.vm.$nextTick();
}

// 整个模拟区的正文以“开始模拟”按钮所在分区为准，不限于五维子区块。
function sectionText(view: ReturnType<typeof mount>) {
  return (
    view.get('[data-testid="simulation-run"]').element.closest('section')
      ?.textContent ?? ''
  );
}

it('无状态案例：整个模拟区无 STATELESS 与目录原码，保留标题、业务日、对象名和工资组', async () => {
  const view = await drawer();
  await pick(view, 'simulation-case', 'safe');
  const text = sectionText(view);
  for (const value of [
    '滨江店排班核对',
    '2026-09-01',
    '北京时间',
    '滨江店',
    'group day',
  ])
    expect(text).toContain(value);
  for (const code of codes) expect(text).not.toContain(code);
  // 整个抽屉正文同样不出现 PRD 第 99 行列举的编码。
  expect(view.text()).not.toMatch(/STORE|STATELESS/u);
  view.unmount();
});

it('仅有编码的单据状态不裸显，保留状态限制并提示资料待核对', async () => {
  const view = await drawer();
  await pick(view, 'simulation-case', 'flow-case');
  const text = sectionText(view);
  expect(text).toContain('2026-09-02');
  expect(text).toContain('hcm.personal.pending');
  expect(text).not.toContain('ready');
  for (const code of codes) expect(text).not.toContain(code);
  view.unmount();
});

it('可读的单据状态原样保留，不误标为待核对', async () => {
  const view = await drawer();
  await pick(view, 'simulation-case', 'named');
  const text = sectionText(view);
  expect(text).toContain('待审');
  expect(text).not.toContain('hcm.personal.pending');
  view.unmount();
});

it('模拟仍按原案例编号请求，结果区同样无原码且不触发真实访问', async () => {
  const view = await drawer();
  await pick(view, 'simulation-case', 'safe');
  await view.get('[data-testid="simulation-run"]').trigger('click');
  await flushPromises();
  expect(api.Simulate).toHaveBeenCalledWith({
    userId: 12,
    caseId: 'safe',
    at: undefined,
  });
  const result = view.get('[data-testid="simulation-result"]').text();
  for (const value of ['ALLOWED', '门店店长', 'audit-31'])
    expect(result).toContain(value);
  expect(view.text()).not.toContain('禁止泄漏正文');
  for (const code of codes) expect(sectionText(view)).not.toContain(code);
  expect(api.UseAccess).not.toHaveBeenCalled();
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  view.unmount();
});

it('工资组缺省的对象不虚构限制，带工资组的对象保留标注', async () => {
  const view = await drawer();
  await pick(view, 'simulation-case', 'flow-case');
  const block = view.get('[data-testid="role-dimensions"]').text();
  expect(block).toContain('西湖店');
  expect(block).not.toContain('group');
  expect(block).not.toContain('day');
  await pick(view, 'simulation-case', 'safe');
  expect(view.get('[data-testid="role-dimensions"]').text()).toBe(
    'range滨江店 · group day',
  );
  view.unmount();
});

it('没有可模拟案例时不渲染模拟条件和五维区块', async () => {
  api.ReadAccess.mockResolvedValue({ ...panel, cases: [] });
  const view = await drawer();
  expect(view.text()).toContain('noRows');
  expect(view.find('[data-testid="simulation-case"]').exists()).toBe(false);
  expect(view.find('[data-testid="role-dimensions"]').exists()).toBe(false);
  view.unmount();
});
