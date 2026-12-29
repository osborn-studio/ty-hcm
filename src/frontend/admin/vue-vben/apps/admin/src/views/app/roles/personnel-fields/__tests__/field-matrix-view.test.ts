// 矩阵视图按逐格元数据禁用不可放开项，缺少元数据时全部只读。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import MatrixView from '../field-matrix.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
}));

const columns = [
  { duty: 'operator', cells: { name: 'read' } },
  { duty: 'storeManager', cells: { name: 'read' } },
];
const global = {
  stubs: {
    ACheckbox: {
      props: ['checked', 'disabled', 'title'],
      emits: ['change'],
      template:
        '<button :disabled="disabled" :title="title" @click="$emit(\'change\')"><slot /></button>',
    },
  },
};

it('不可放开的格子不可点并显示中文原因，其他格子保持联动', async () => {
  const view = mount(MatrixView, {
    props: {
      columns,
      permissions: [
        {
          duty: 'operator',
          field: 'name',
          editable: true,
          allowed: ['none', 'read', 'write'],
          reason: '',
        },
        {
          duty: 'storeManager',
          field: 'name',
          editable: false,
          allowed: ['read'],
          reason: '门店负责人不能仅凭门店身份修改',
        },
      ],
    },
    global,
  });
  const locked = view.get('[data-testid="write-storeManager-name"]');
  expect(locked.attributes('disabled')).toBeDefined();
  expect(locked.attributes('title')).toBe('门店负责人不能仅凭门店身份修改');
  await locked.trigger('click');
  expect(view.emitted('change')).toBeUndefined();

  await view.get('[data-testid="write-operator-name"]').trigger('click');
  expect(view.emitted('change')).toEqual([['operator', 'name', 'write']]);
});

it('允许只看不能改时写框禁用，看框仍可切换', async () => {
  const view = mount(MatrixView, {
    props: {
      columns: [{ duty: 'operator', cells: { name: 'read' } }],
      permissions: [
        {
          duty: 'operator',
          field: 'name',
          editable: true,
          allowed: ['none', 'read'],
          reason: '只允许查看',
        },
      ],
    },
    global,
  });
  expect(
    view.get('[data-testid="write-operator-name"]').attributes('disabled'),
  ).toBeDefined();
  await view.get('[data-testid="read-operator-name"]').trigger('click');
  expect(view.emitted('change')).toEqual([['operator', 'name', 'none']]);
});

it('未提供逐格编辑元数据时所有格子只读', () => {
  const view = mount(MatrixView, { props: { columns }, global });
  expect(
    view.get('[data-testid="read-operator-name"]').attributes('disabled'),
  ).toBeDefined();
  expect(
    view.get('[data-testid="write-operator-name"]').attributes('disabled'),
  ).toBeDefined();
});
