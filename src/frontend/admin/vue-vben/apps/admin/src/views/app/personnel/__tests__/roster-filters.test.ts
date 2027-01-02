// 筛选区：常用的露出，其余收起，改条件不丢，重置回到全部。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import RosterFilters from '../roster-filters.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));

// 组件库控件换成原生标签，只看值和次序。
const field = {
  props: ['value'],
  emits: ['update:value'],
  template:
    '<input :value="value" @input="$emit(\'update:value\', $event.target.value)" />',
};
const button = {
  props: ['htmlType'],
  template: '<button :type="htmlType || \'button\'"><slot/></button>',
};

// 名册返回的可选项，含一项未收录门店。
const options = {
  company: [{ label: '合成甲公司', value: 'C1' }],
  store: [{ label: '一店', value: 'S1' }],
};
function open(initial?: string) {
  return mount(RosterFilters, {
    props: { options, initial },
    attachTo: document.body,
    global: {
      stubs: {
        'a-button': button,
        'a-date-picker': field,
        'a-input': field,
        'a-select': field,
      },
    },
  });
}

it('姓名、门店和日期直接露出，公司部门岗位状态收在更多筛选里', async () => {
  const view = open();
  const more = view.get('[aria-controls]');
  expect(more.attributes('aria-expanded')).toBe('false');
  const panel = view.get(`#${more.attributes('aria-controls')}`);
  const shown = (id: string) => panel.find(`[id$="${id}"]`).exists();
  for (const id of ['company', 'department', 'position', 'status'])
    expect(shown(id)).toBe(true);
  for (const id of ['search', 'store', 'day']) expect(shown(id)).toBe(false);
  await more.trigger('click');
  expect(more.attributes('aria-expanded')).toBe('true');
  // 每个控件都有对应的文字名称。
  for (const label of view.findAll('label'))
    expect(view.find(`[id="${label.attributes('for')}"]`).exists()).toBe(true);
  view.unmount();
});

it('提交时带上全部条件，收起后仍标出用了几项', async () => {
  const view = open();
  await view.get('[id$="search"]').setValue('0008');
  await view.get('[id$="company"]').setValue('C1');
  await view.get('form').trigger('submit');
  expect(view.emitted('search')?.[0]?.[0]).toMatchObject({
    company: 'C1',
    search: '0008',
  });
  expect(view.get('[aria-controls]').text()).toContain('used:1');
  view.unmount();
});

it('重置清空全部条件后重新查询', async () => {
  const view = open('合成上级');
  expect(view.get<HTMLInputElement>('[id$="search"]').element.value).toBe(
    '合成上级',
  );
  await view.get('[data-reset]').trigger('click');
  const [values] = view.emitted('search')?.[0] ?? [];
  expect(Object.values(values as object).filter(Boolean)).toEqual([]);
  view.unmount();
});

// 名册页回填公司当天和顶栏带来的文字，都不触发查询。
it('回填日期和姓名不重复查询', async () => {
  const view = open();
  view.vm.fill({ day: '2026-12-28' });
  await view.vm.$nextTick();
  expect(view.get<HTMLInputElement>('[id$="day"]').element.value).toBe(
    '2026-12-28',
  );
  view.vm.fill({ search: '合成上级' }, true);
  await view.vm.$nextTick();
  expect(view.get<HTMLInputElement>('[id$="day"]').element.value).toBe('');
  expect(view.emitted('search')).toBeUndefined();
  view.unmount();
});
