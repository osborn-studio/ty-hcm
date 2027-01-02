// 手机上按角色或按资料逐项看，同一时刻每个格子只出现一次，看改规则与表格一致。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import FieldList from '../field-list.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
}));

const columns = [
  { duty: 'operator', cells: { name: 'write', phone: 'read' } },
  { duty: 'storeManager', cells: { name: 'read', phone: 'none' } },
];
// 只有门店负责人的姓名锁住，其他格子都能改。
const permissions = columns.flatMap(({ duty }) =>
  ['name', 'phone'].map((field) => ({
    duty,
    field,
    editable: !(duty === 'storeManager' && field === 'name'),
    allowed: ['none', 'read', 'write'],
    reason: duty === 'storeManager' && field === 'name' ? '不能修改' : '',
  })),
);
const global = {
  stubs: {
    ACheckbox: {
      props: ['checked', 'disabled'],
      emits: ['change'],
      template:
        '<button :disabled="disabled" @click="$emit(\'change\')"><slot /></button>',
    },
    ASelect: {
      props: ['value', 'options'],
      emits: ['update:value'],
      template: '<div data-testid="pick" :data-value="value"></div>',
    },
  },
};

// 当前页面上全部格子的编号。
function cells(view: ReturnType<typeof open>) {
  return view
    .findAll('[data-testid^="read-"]')
    .map((cell) => cell.attributes('data-testid'));
}
// 切到另一种看法。
async function choose(view: ReturnType<typeof open>, label: string) {
  const buttons = view.findAll('[aria-pressed]');
  await buttons.find((button) => button.text() === label)?.trigger('click');
}
function open(extra = {}) {
  return mount(FieldList, {
    props: { columns, permissions, ...extra },
    global,
  });
}

it('先按角色看，一次只列一个角色的全部资料', () => {
  const view = open();
  expect(cells(view)).toEqual(['read-operator-name', 'read-operator-phone']);
  expect(view.findAll('li')).toHaveLength(2);
  expect(view.find('table').exists()).toBe(false);
});

it('换成按资料看，列出每个角色对这类资料能做什么', async () => {
  const view = open();
  await choose(view, 'osAccess.fields.byField');
  expect(cells(view)).toEqual(['read-operator-name', 'read-storeManager-name']);
  expect(view.text()).toContain('personnelFields.duties.storeManager');
  expect(view.text()).toContain('不能修改');
});

it('看改规则与表格相同，锁住的格子点了没有变化', async () => {
  const view = open();
  await view.get('[data-testid="write-operator-phone"]').trigger('click');
  expect(view.emitted('change')).toEqual([['operator', 'phone', 'write']]);
  await choose(view, 'osAccess.fields.byField');
  await view.get('[data-testid="write-storeManager-name"]').trigger('click');
  expect(view.emitted('change')).toHaveLength(1);
});

it('和公司设置不同的资料写出文字，不只靠底色', () => {
  const view = open({
    compareColumns: [{ duty: 'operator', cells: { name: 'read' } }],
  });
  const rows = view.findAll('li');
  expect(rows[0]?.text()).toContain('osAccess.fields.differs');
  expect(rows[1]?.text()).toContain('osAccess.fields.differs');
  expect(open().text()).not.toContain('osAccess.fields.differs');
});
