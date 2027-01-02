// 只管几家店的人改用户：看不到的归属只说有几个并原样保留，别人的联系方式不出现。
import type { FormInstance } from 'ant-design-vue';

import type { Row } from '../../../../directory/model';

import { h, nextTick, ref } from 'vue';

import { mount } from '@vue/test-utils';
import { Form, Select, TreeSelect } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import { bookUserChange, initial } from '../../../../directory/model';
import UserDrawer from '../user-drawer.vue';

// 账号下面的几个办理入口各有自己的测试。
const blank = vi.hoisted(() => () => ({ default: { template: '<i />' } }));
vi.mock('../agent-tokens.vue', blank);
vi.mock('../feishu-link.vue', blank);
vi.mock('../my-entry-issue.vue', blank);
vi.mock('../password-reset.vue', blank);
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  // 带数量的词条把数量也写出来，方便核对。
  useI18n: () => ({
    t: (key: string, values?: { n?: number }) =>
      values?.n === undefined ? key : `${key}:${values.n}`,
  }),
}));

// 归属两家店，只看得到一店。编号取得特别，一眼能认出来。
const saved: Row = {
  id: 7,
  version: '3',
  username: 'sample-a',
  realname: '测试甲',
  status: 'NORMAL',
  orgUnitIds: [1, 9021],
  positionIds: [10, 9031],
  primaryPositionId: 10,
  roleIds: [],
};
const options = {
  org: [{ id: 1, name: '一店', status: 'ON' }],
  position: [
    { id: 10, name: '接待', orgUnitId: 1, status: 'ON' },
    { id: 11, name: '排班', orgUnitId: 1, status: 'ON' },
  ],
  permission: [],
  role: [],
  user: [],
};

// 在真实表单里打开，草稿随页面更新。
function open(row: Row, rights: { scoped?: boolean; self?: boolean }) {
  const model = ref<Row>(structuredClone(row));
  const form = ref<FormInstance>();
  const view = mount({
    render: () =>
      h(Form, { ref: form, model: model.value }, () =>
        h(UserDrawer, {
          books: true,
          modelValue: model.value,
          'onUpdate:modelValue': (value: Row) => {
            model.value = value;
          },
          options,
          ...rights,
        }),
      ),
  });
  return { form, model, view };
}
type Page = ReturnType<typeof open>['view'];
const orgs = (view: Page) =>
  view.get('[data-testid="field-orgUnitIds"]').getComponent(TreeSelect);
const choice = (view: Page, name: string) =>
  view.get(`[data-testid="field-${name}"]`).getComponent(Select);

it('看不到的组织和岗位不显示编号，只说有几个', () => {
  const { view } = open(saved, { scoped: true });
  expect(orgs(view).props('value')).toEqual([1]);
  expect(view.get('[data-testid="hidden-orgs"]').text()).toBe('hiddenOrgs:1');
  expect(view.get('[data-testid="hidden-positions"]').text()).toBe(
    'hiddenPositions:1',
  );
  expect(view.text()).not.toMatch(/9021|9031/u);
  view.unmount();
});

it('都看得到时不出现这两句', () => {
  const row = { ...saved, orgUnitIds: [1], positionIds: [10] };
  const { view } = open(row, { scoped: true });
  expect(view.find('[data-testid="hidden-orgs"]').exists()).toBe(false);
  expect(view.find('[data-testid="hidden-positions"]').exists()).toBe(false);
  view.unmount();
});

it('改组织和岗位时，看不到的归属原样保留', async () => {
  const { model, view } = open(saved, { scoped: true });
  choice(view, 'positionIds').vm.$emit('update:value', [10, 11]);
  expect(model.value.positionIds?.toSorted()).toEqual([10, 11, 9031]);
  // 改岗位会换一份草稿，等页面接到新的再改组织。清空控件也只清看得到的。
  await nextTick();
  orgs(view).vm.$emit('update:value', []);
  expect(model.value.orgUnitIds).toEqual([9021]);
  view.unmount();
});

it('主岗看不到时说明原因并锁住，不当成没有选', async () => {
  const row = { ...saved, primaryPositionId: 9031 };
  const { form, view } = open(row, { scoped: true });
  expect(choice(view, 'primaryPositionId').props('disabled')).toBe(true);
  expect(view.get('[data-testid="hidden-primary"]').text()).toBe(
    'hiddenPrimary primaryAdmin',
  );
  await form.value?.validateFields(['primaryPositionId']);
  view.unmount();
});

it('系统管理员可以换掉已停用的主岗', () => {
  const { view } = open({ ...saved, primaryPositionId: 9031 }, {});
  expect(choice(view, 'primaryPositionId').props('disabled')).toBe(false);
  expect(view.get('[data-testid="hidden-primary"]').text()).toBe(
    'hiddenPrimary',
  );
  view.unmount();
});

it('去掉看得到的岗位后只剩一个看不到的，不再要求选主岗', async () => {
  const { form, model, view } = open(saved, { scoped: true });
  choice(view, 'positionIds').vm.$emit('update:value', []);
  expect(model.value.positionIds).toEqual([9031]);
  await form.value?.validateFields(['primaryPositionId']);
  view.unmount();
});

it('别人的联系方式换成一句说明，保存时也不提交', () => {
  const { model, view } = open(saved, { scoped: true });
  expect(view.find('[data-testid="field-phone"]').exists()).toBe(false);
  expect(view.find('[data-testid="field-email"]').exists()).toBe(false);
  expect(view.get('[data-testid="contact-hidden"]').text()).toBe(
    'contactHidden',
  );
  // 与页面打开抽屉时一样先补空值，两份草稿从同一份来。
  const before = { ...initial('user', true), ...saved };
  const next = { ...before, ...model.value, realname: '测试乙' };
  const sent = bookUserChange(before, next, 'q');
  expect(sent?.updateMask).toEqual(['realname']);
  expect(Object.keys(sent?.data ?? {})).toEqual(['realname']);
  view.unmount();
});

it('本人、系统管理员和新建时照常填联系方式', () => {
  const cases = [
    { rights: { scoped: true, self: true }, row: saved },
    { rights: {}, row: saved },
    { rights: { scoped: true }, row: { status: 'NORMAL' } },
  ];
  for (const { rights, row } of cases) {
    const { view } = open(row, rights);
    expect(view.find('[data-testid="field-phone"]').exists()).toBe(true);
    expect(view.find('[data-testid="contact-hidden"]').exists()).toBe(false);
    view.unmount();
  }
});

it('只管几家店的人新建用户要选组织，系统管理员可以不选', async () => {
  const fresh = { orgUnitIds: [], positionIds: [], status: 'NORMAL' };
  const store = open(fresh, { scoped: true });
  await expect(
    store.form.value?.validateFields(['orgUnitIds']),
  ).rejects.toBeDefined();
  orgs(store.view).vm.$emit('update:value', [1]);
  await store.form.value?.validateFields(['orgUnitIds']);
  store.view.unmount();
  // 不受范围限制的人沿用原来的规则。
  const admin = open(fresh, {});
  await admin.form.value?.validateFields(['orgUnitIds']);
  admin.view.unmount();
});
