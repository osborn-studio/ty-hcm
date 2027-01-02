// 01-03 普通权限抽屉只展示业务名称；五维原值仅由管理模板显式选用后回显。
import type {
  AccessPanel,
  TemplateItem,
} from '#/api/composables/enterprise-access';
import type {
  RoleTemplate,
  TemplateRule,
} from '#/api/composables/enterprise-roles';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import RuleText from '../../permission/role/rule-text.vue';
import AccessDrawer from '../access-drawer.vue';
import Dimensions from '../dimensions.vue';
import DirectEditor from '../direct-editor.vue';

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

// 形态取自后端受控目录：资源、动作、类别、字段、流程和状态均为编码，只有事项和对象带展示名。
const raw = {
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
const panel = {
  userId: 12,
  bookId: '6',
  guardVersion: '77',
  revision: 'g77',
  timeZone: 'Asia/Shanghai',
  catalog: { bookId: '6', sourceVersion: 'v3', items: [raw] },
  current: [],
  direct: [],
  cases: [
    {
      id: 'safe',
      itemId: 'schedule.view',
      objectId: 'river',
      title: '滨江店排班核对',
      day: '2026-09-01',
      state: '待审',
      download: false,
    },
  ],
} as AccessPanel;
const impact = {
  action: 'GRANT',
  itemName: '查看排班',
  objectName: '滨江店',
  // 即时起点省略，申请截止来自上海输入 2099-12-01 00:00。
  until: '2099-11-30T16:00:00Z',
  effect: 'ALLOW',
  tasks: '0',
  affected: '0',
};
beforeEach(() => {
  vi.resetAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('6');
  api.ReadAccess.mockResolvedValue(panel);
  api.PreviewDirect.mockResolvedValue(impact);
  api.ApplyDirect.mockResolvedValue({ id: '89', version: '1' });
});
afterEach(() => bookEpoch.logout());

// 选择器按核准 ID 触发，不能按可见标签构造权限。
async function pick(view: ReturnType<typeof mount>, id: string, value: string) {
  view
    .get(`[data-testid="${id}"]`)
    .getComponent(Select)
    .vm.$emit('update:value', value);
  await view.vm.$nextTick();
}

it('普通权限抽屉默认只显示对象名称和工资组，不显示五维编码和内部号', () => {
  const view = mount(Dimensions, { props: { ids: ['river'], item: raw } });
  const text = view.get('[data-testid="role-dimensions"]').text();
  expect(text).toContain('滨江店');
  expect(text).toContain('day');
  // 未选对象与其他对象的原值均不进入普通展示。
  for (const code of [...codes, '西湖店']) expect(text).not.toContain(code);
  view.unmount();
});

it('普通展示保留术语与定义结构，仅含数据范围一项', () => {
  const view = mount(Dimensions, { props: { ids: ['river'], item: raw } });
  const block = view.get('[data-testid="role-dimensions"]');
  expect(block.element.tagName).toBe('DL');
  expect(block.findAll('dt').map((term) => term.text())).toEqual(['range']);
  expect(block.findAll('dd').map((value) => value.text())).toEqual([
    '滨江店 · group day',
  ]);
  view.unmount();
});

it('普通权限抽屉未选对象时不渲染五维区块', () => {
  const view = mount(Dimensions, { props: { ids: [], item: raw } });
  expect(view.find('[data-testid="role-dimensions"]').exists()).toBe(false);
  view.unmount();
});

it('已选对象缺名称时提示资料待核对，不以内部号充当名称', () => {
  const view = mount(Dimensions, {
    props: {
      ids: ['river'],
      item: {
        ...raw,
        objects: [
          { id: 'river', kind: 'STORE', name: undefined, group: undefined },
        ],
      },
    },
  });
  const text = view.get('[data-testid="role-dimensions"]').text();
  expect(text).toContain('hcm.personal.pending');
  expect(text).not.toMatch(/river|STORE/u);
  view.unmount();
});

it('管理模板显式选用高级信息时回显完整五维条件', () => {
  const view = mount(Dimensions, {
    props: { advanced: true, ids: ['river'], item: raw },
  });
  const block = view.get('[data-testid="role-dimensions"]');
  expect(block.findAll('dt').map((term) => term.text())).toEqual([
    'menu',
    'action',
    'range',
    'field',
    'flow',
  ]);
  const text = block.text();
  for (const value of [
    'schedule',
    'view',
    'STORE',
    '滨江店',
    'day',
    'wage',
    'masked',
    'manager',
    'review',
    'STATELESS',
  ])
    expect(text).toContain(value);
  // 高级核对信息同样只覆盖本次已选对象。
  expect(text).not.toContain('西湖店');
  view.unmount();
});

it('管理模板缺名称时仍按内部号回显原依据', () => {
  const view = mount(Dimensions, {
    props: {
      advanced: true,
      ids: ['river'],
      item: {
        ...raw,
        objects: [
          { id: 'river', kind: 'STORE', name: undefined, group: undefined },
        ],
      },
    },
  });
  expect(view.get('[data-testid="role-dimensions"]').text()).toContain('river');
  view.unmount();
});

it('角色模板回显保留五维条件', () => {
  const target = {
    catalogs: [{ bookId: '6', sourceVersion: 'v3', items: [raw] }],
  } as RoleTemplate;
  const rule = {
    bookId: '6',
    itemId: 'schedule.view',
    objectIds: ['river'],
    sourceVersion: 'v3',
    until: '2099-01-02T00:00:00Z',
  } as TemplateRule;
  const view = mount(RuleText, { props: { target, rule } });
  const text = view.get('[data-testid="role-dimensions"]').text();
  for (const value of [
    'schedule',
    'view',
    'STORE',
    '滨江店',
    'day',
    'STATELESS',
  ])
    expect(text).toContain(value);
  view.unmount();
});

it('普通权限抽屉选中对象后无原始编码，预览仍按原稳定键提交', async () => {
  const view = mount(DirectEditor, { props: { panel, writable: true } });
  await pick(view, 'direct-item', 'schedule.view');
  await pick(view, 'direct-object', 'river');
  const block = view.get('[data-testid="role-dimensions"]').text();
  expect(block).toContain('滨江店');
  for (const code of codes) expect(block).not.toContain(code);
  // 整个抽屉正文不出现 PRD 第 99 行列举的编码。
  expect(view.text()).not.toMatch(/STORE|STATELESS/u);
  await view.get('[data-testid="direct-until"]').setValue('2099-12-01T00:00');
  await view.get('[data-testid="direct-date-from"]').setValue('2026-09-01');
  await view.get('[data-testid="direct-date-to"]').setValue('2026-09-30');
  await view.get('[data-testid="direct-reason"]').setValue('临时允许');
  await view.get('[data-testid="direct-preview"]').trigger('click');
  await flushPromises();
  // 展示改动不触碰申请载荷，事项与对象仍按稳定键提交。
  expect(api.PreviewDirect).toHaveBeenCalledWith(
    expect.objectContaining({
      action: 'GRANT',
      itemId: 'schedule.view',
      objectId: 'river',
    }),
  );
  view.unmount();
});

it('同一抽屉的模拟区同样只显示业务名称', async () => {
  const view = mount(AccessDrawer, {
    props: { row: { id: 12, status: 'NORMAL', realname: '李店长' }, actor: 8 },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
  await flushPromises();
  await pick(view, 'simulation-case', 'safe');
  const blocks = view.findAll('[data-testid="role-dimensions"]');
  expect(blocks).toHaveLength(1);
  const text = blocks[0]?.text() ?? '';
  expect(text).toContain('滨江店');
  for (const code of codes) expect(text).not.toContain(code);
  view.unmount();
});
