import { defineComponent, h } from 'vue';

// 清单标题的件数、到期提醒，以及同一业务页有多份缓存时由谁响应地址。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import { dueOf, unfinished } from '../progress';
import { routeOwner } from '../route-owner';
import RowActions from '../row-actions.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

it('没办完的件数只加在办的几种进度，服务端没给数量时不当成 0', () => {
  const tabs = [
    { name: 'all', count: '20' },
    { name: 'draft', count: '1' },
    { name: 'pending', count: '2' },
    { name: 'blocked', count: '3' },
    { name: 'ready', count: '4' },
    { name: 'failed', count: '5' },
    { name: 'applied', count: '6' },
    { name: 'cancelled', count: '7' },
  ];
  expect(unfinished(tabs)).toBe(15);
  expect(unfinished([{ name: 'draft' }, { name: 'ready' }])).toBeUndefined();
  expect(unfinished([{ name: 'ready', count: '0' }])).toBe(0);
});

it.each([
  ['2027-01-04', { kind: 'bad', key: 'over', count: 1 }],
  ['2027-01-05', { kind: 'warn', key: 'today', count: 0 }],
  ['2027-01-08', { kind: 'warn', key: 'soon', count: 3 }],
  ['2027-01-09', undefined],
  ['', undefined],
])('最后一天是 %s 时，今天 1 月 5 日', (day, expected) => {
  expect(dueOf(day, '2027-01-05')).toEqual(expected);
});

it('后端没给公司今天的日期就不推算到期', () => {
  expect(dueOf('2027-01-04')).toBeUndefined();
});

// 路由外壳以完整地址作键，旧地址的那一份留在缓存里。
it('缓存里的旧页面不响应新地址', () => {
  const seen: boolean[] = [];
  const route = { fullPath: '/move?kind=new' };
  const Page = defineComponent(() => {
    seen.push(routeOwner(route)());
    return () => h('i');
  });
  mount(() => [h(Page, { key: '/move' }), h(Page, { key: '/move?kind=new' })]);
  expect(seen).toEqual([false, true]);
  // 没有外壳时照常响应。
  mount(Page);
  expect(seen.at(-1)).toBe(true);
});

it('电脑上异动和离职把获准的动作全部列出，不收进更多', () => {
  const view = mount(RowActions, {
    props: {
      actions: [
        { key: 'VIEW', label: '查看' },
        { danger: true, key: 'DELETE', label: '删除' },
      ],
      spread: true,
    },
  });
  expect(view.findAll('button').map((x) => x.text())).toEqual(['查看', '删除']);
  void view.findAll('button')[1]?.trigger('click');
  expect(view.emitted('choose')).toEqual([['DELETE']]);
});
