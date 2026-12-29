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
      editable: true,
      restrictions: { 'storeManager:name': '门店负责人不能仅凭门店身份修改' },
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

it('未提供逐格编辑元数据时所有格子只读', () => {
  const view = mount(MatrixView, { props: { columns }, global });
  expect(
    view.get('[data-testid="read-operator-name"]').attributes('disabled'),
  ).toBeDefined();
  expect(
    view.get('[data-testid="write-operator-name"]').attributes('disabled'),
  ).toBeDefined();
});
