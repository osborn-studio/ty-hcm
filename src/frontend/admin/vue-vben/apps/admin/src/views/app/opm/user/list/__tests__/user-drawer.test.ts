// 在真实 Ant 表单中验证账号岗位的联动、用户备注及旧模式兼容。
import type { FormInstance } from 'ant-design-vue';

import type { Row } from '../../../../directory/model';

import { h, ref } from 'vue';

import { mount } from '@vue/test-utils';
import { Form, Select } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import UserDrawer from '../user-drawer.vue';

// AI 工具登录另有测试，这里不让它去连接口。
vi.mock('../agent-tokens.vue', () => ({ default: { template: '<i />' } }));
// 重置密码另有测试。
vi.mock('../password-reset.vue', () => ({ default: { template: '<i />' } }));
vi.mock('@vben/locales', () => ({
  // 用户抽屉同时挂载员工专号激活入口，保留该组件使用的全局翻译。
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

function editor(books: boolean, managedRoles: number[] = []) {
  const model = ref<Row>({
    id: 7,
    username: 'store',
    realname: '负责人',
    status: 'NORMAL',
    orgUnitIds: [1],
    positionIds: [10, 11],
    roleIds: [6],
  });
  const options = {
    org: [{ id: 1, name: '甲', status: 'ON' }],
    user: [],
    permission: [],
    role: [
      { id: 6, name: '在管角色', status: 'ON' },
      { id: 8, name: '普通角色', status: 'ON' },
    ],
    position: [
      { id: 10, orgUnitId: 1, status: 'ON', name: '接待' },
      { id: 11, orgUnitId: 1, status: 'ON', name: '运营' },
      { id: 12, orgUnitId: 2, status: 'ON', name: '总务' },
    ],
  };
  const form = ref<FormInstance>();
  const view = mount({
    render: () =>
      h(Form, { ref: form, model: model.value }, () =>
        h(UserDrawer, {
          books,
          managedRoles,
          modelValue: model.value,
          options,
          'onUpdate:modelValue': (value: Row) => {
            model.value = value;
          },
        }),
      ),
  });
  return { form, model, view };
}

it('账套分配只在范围区办理，编辑普通角色保留已有的受管投影', () => {
  const { view, model } = editor(true, [6]);
  const selector = view
    .get('[data-testid="field-roleIds"]')
    .getComponent(Select);
  expect(selector.props('options')?.map((item) => item.value)).toEqual([8]);
  expect(selector.props('value')).toEqual([]);
  selector.vm.$emit('update:value', [8]);
  expect(model.value.roleIds?.toSorted()).toEqual([6, 8]);
  view.unmount();
});

it('未选账旧目录没有主岗或用户备注控件', () => {
  const { view } = editor(false);
  expect(view.find('[data-testid="field-primaryPositionId"]').exists()).toBe(
    false,
  );
  expect(view.find('[data-testid="field-description"]').exists()).toBe(false);
  view.unmount();
});

it('多选岗位后须明确主岗，其他为兼岗，备注不会覆盖角色', async () => {
  const { view, model, form } = editor(true);
  expect(view.text()).toContain('accountOnly');
  const primary = view
    .get('[data-testid="field-primaryPositionId"]')
    .getComponent(Select);
  expect(primary.props('options')?.map((row) => row.value)).toEqual([10, 11]);
  await expect(
    form.value?.validateFields(['primaryPositionId']),
  ).rejects.toBeDefined();
  primary.vm.$emit('update:value', 10);
  await view
    .get('[data-testid="field-description"] textarea')
    .setValue('店长兼运营');
  await form.value?.validateFields(['primaryPositionId']);
  expect(view.get('[data-testid="secondary-positions"]').text()).toContain(
    '运营',
  );
  expect(model.value).toMatchObject({
    primaryPositionId: 10,
    description: '店长兼运营',
    roleIds: [6],
  });
  view
    .get('[data-testid="field-positionIds"]')
    .getComponent(Select)
    .vm.$emit('update:value', [11]);
  expect(model.value.primaryPositionId).toBe(0);
  view.unmount();
});

it('取消组织后隐藏失配候选并保留原岗，须明确处理后才能提交', async () => {
  const { view, model, form } = editor(true);
  model.value.orgUnitIds = [];
  await view.vm.$nextTick();
  expect(
    view
      .get('[data-testid="field-positionIds"]')
      .getComponent(Select)
      .props('options'),
  ).toEqual([]);
  expect(model.value.positionIds).toEqual([10, 11]);
  await expect(
    form.value?.validateFields(['positionIds']),
  ).rejects.toBeDefined();
  await view.get('[data-testid="clear-outside-positions"]').trigger('click');
  expect(model.value.positionIds).toEqual([]);
  await form.value?.validateFields(['positionIds', 'primaryPositionId']);
  view.unmount();
});
