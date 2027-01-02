// 审批、异动、离职清单共用的外壳：页头、分段、筛选、手机清单和翻页。
import { defineComponent, h } from 'vue';

import { mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import RowActions from '../row-actions.vue';
import { ticketRows } from '../rows';
import TicketFrame from '../ticket-frame.vue';
import TicketPager from '../ticket-pager.vue';
import TicketQuery from '../ticket-query.vue';

// 手机宽度由测试指定，词条原样返回键名和参数。
const port = vi.hoisted(() => ({ form: vi.fn(), phone: { value: false } }));
vi.mock('../phone', async () => {
  const { ref } = await import('vue');
  return { usePhone: () => ref(port.phone.value) };
});
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
// 只观察交给表单的字段和动作。
const api = {
  getValues: vi.fn(async () => ({ keyword: '甲' })),
  resetForm: vi.fn(async () => undefined),
  setState: vi.fn(),
  validateAndSubmitForm: vi.fn(),
};
vi.mock('#/adapter/form', () => ({
  useVbenForm: (config: object) => {
    port.form(config);
    return [
      defineComponent({
        setup:
          (_, { slots }) =>
          () =>
            h('form', slots['submit-before']?.()),
      }),
      api,
    ];
  },
}));
beforeEach(() => {
  vi.clearAllMocks();
  port.phone.value = false;
});

// 清单外壳的最少参数。
const base = {
  active: 'a',
  empty: '还没有单据',
  label: '审批清单',
  pages: { current: 1, size: 20, total: 2 },
  rows: [{ id: '1' }, { id: '2' }],
  tabs: [
    { count: '2', key: 'a', label: '等我办的' },
    { count: '0', key: 'b', label: '卡住的单据' },
  ],
  title: '2 件等你办',
};
const slots = { default: '<table />', row: '<b>一行</b>' };

it('电脑上只画表格，手机上只画清单', () => {
  const desk = mount(TicketFrame, { props: base, slots });
  expect(desk.get('h1').text()).toBe('2 件等你办');
  expect(desk.find('ul').exists()).toBe(false);
  port.phone.value = true;
  const phone = mount(TicketFrame, { props: base, slots });
  // 表格只在后台负责取数，不占位置，读屏也读不到。
  expect(phone.get('.ticket-sheet').attributes('style')).toContain('none');
  expect(phone.findAll('ul b')).toHaveLength(2);
  expect(phone.get('ul').attributes('aria-label')).toBe('审批清单');
});

it('分段按钮带数量，切换交给页面', async () => {
  const view = mount(TicketFrame, { props: base, slots });
  const tabs = view.findAll('[aria-pressed]');
  expect(tabs.map((tab) => tab.text())).toEqual(['等我办的 2', '卡住的单据 0']);
  await tabs[1]?.trigger('click');
  expect(view.emitted('update:active')).toEqual([['b']]);
});

// 四种情况说法不同，都不写成 0 件。
it.each([
  [{ busy: true }, 'os.state.loading'],
  [{ message: '网络断开了' }, '网络断开了'],
  [{ message: 'personnel.denied' }, 'os.state.deniedHint'],
  [{}, '还没有单据'],
])('手机清单没有行时说明原因 %o', (state, text) => {
  port.phone.value = true;
  const view = mount(TicketFrame, {
    props: { ...base, ...state, rows: [] },
    slots,
  });
  expect(view.find('ul').exists()).toBe(false);
  expect(view.text()).toContain(text);
});

it('读取失败可以重试，空清单只有一处状态播报', async () => {
  port.phone.value = true;
  const view = mount(TicketFrame, {
    props: { ...base, message: '断开', rows: [] },
    slots,
  });
  expect(view.find('[role=alert]').exists()).toBe(true);
  await view.get('[data-testid=ticket-retry]').trigger('click');
  expect(view.emitted('retry')).toHaveLength(1);
  await view.setProps({ message: '' });
  expect(view.findAll('[role=status]').map((x) => x.text())).toEqual([
    '还没有单据',
  ]);
});

it('手机翻页写明第几页，到头就停用', async () => {
  const view = mount(TicketPager, {
    props: { current: 2, size: 20, total: 41 },
  });
  expect(view.text()).toContain('osMoves.pager.at:2,3');
  const [prev, next] = view.findAll('button');
  await next?.trigger('click');
  await prev?.trigger('click');
  expect(view.emitted('turn')).toEqual([[3], [1]]);
  await view.setProps({ current: 3 });
  expect(view.findAll('button')[1]?.attributes('disabled')).toBeDefined();
  // 只有一页时不占地方。
  await view.setProps({ current: 1, total: 20 });
  expect(view.find('nav').exists()).toBe(false);
});

// 常用条件一直露出，其余收起但不丢已填的内容。
const fields = ['keyword', 'matter', 'storeId', 'dates'].map((fieldName) => ({
  component: 'Input' as const,
  fieldName,
  label: fieldName,
}));
it('收起的条件仍留在表单里，展开后按钮说明在用几个', async () => {
  const view = mount(TicketQuery, {
    props: {
      common: ['keyword', 'matter'],
      schema: fields,
      used: { dates: 1 },
    },
  });
  const shown = (call: { schema: { formItemClass?: string }[] }) =>
    call.schema.map((field) => !field.formItemClass?.includes('hidden'));
  expect(shown(port.form.mock.calls[0]?.[0])).toEqual([
    true,
    true,
    false,
    false,
  ]);
  const more = view.get('[aria-expanded]');
  expect(more.text()).toBe('osMoves.query.moreUsed:1');
  await more.trigger('click');
  expect(more.attributes('aria-expanded')).toBe('true');
  expect(shown(api.setState.mock.calls[0]?.[0])).toEqual([
    true,
    true,
    true,
    true,
  ]);
});

it('字段都常用时不放展开按钮，重置后立即按默认值查询', async () => {
  const view = mount(TicketQuery, {
    props: { common: ['keyword'], schema: fields.slice(0, 1) },
  });
  expect(view.find('[aria-expanded]').exists()).toBe(false);
  await port.form.mock.calls[0]?.[0].handleReset();
  expect(api.resetForm).toHaveBeenCalledOnce();
  expect(view.emitted('search')).toEqual([[{ keyword: '甲' }]]);
});

it('一行只露一个动作，其余收进更多', async () => {
  const view = mount(RowActions, {
    attachTo: document.body,
    props: {
      actions: [
        { key: 'EDIT', label: '继续填写' },
        { danger: true, key: 'DELETE', label: '删除' },
      ],
      name: '合成甲',
    },
  });
  const buttons = view.findAll('button');
  expect(buttons[0]?.text()).toBe('继续填写');
  // 更多按钮写明是谁的，读屏不会听到一串一样的名字。
  expect(buttons[1]?.attributes('aria-label')).toBe('osMoves.more:合成甲');
  await buttons[0]?.trigger('click');
  await buttons[1]?.trigger('click');
  await vi.waitFor(() =>
    expect(document.querySelector('[role=menuitem]')).toBeTruthy(),
  );
  document.querySelector<HTMLElement>('[role=menuitem]')?.click();
  expect(view.emitted('choose')).toEqual([['EDIT'], ['DELETE']]);
  await view.setProps({ actions: [{ key: 'VIEW', label: '查看' }] });
  expect(view.findAll('button')).toHaveLength(1);
  view.unmount();
});

it('表格和手机清单共用最后一次读取，清场后不留旧行', async () => {
  const list = ticketRows<{ id: string }>();
  // 第一次读得慢，第二次先回来。
  let finish = (_reply: { items: { id: string }[]; total: number }) => {};
  const reply = new Promise<{ items: { id: string }[]; total: number }>(
    (resolve) => (finish = resolve),
  );
  const slow = list.read({ page: 1, pageSize: 20 }, () => reply);
  expect(list.busy.value).toBe(true);
  await list.read({ page: 2, pageSize: 20 }, async () => ({
    items: [{ id: '新' }],
    total: 21,
  }));
  finish({ items: [{ id: '旧' }], total: 1 });
  await slow;
  expect(list.rows.value).toEqual([{ id: '新' }]);
  expect(list.pages.value).toEqual({ current: 2, size: 20, total: 21 });
  expect(list.busy.value).toBe(false);
  list.clear();
  expect(list.rows.value).toEqual([]);
  expect(list.pages.value.total).toBe(0);
});

it('手机翻页沿用表格自己的页码，不另发一套请求', async () => {
  const pager = { currentPage: 1 };
  const query = vi.fn();
  const list = ticketRows();
  list.turn({ grid: { getProxyInfo: () => ({ pager }) }, query }, 3);
  expect(pager.currentPage).toBe(3);
  expect(query).toHaveBeenCalledOnce();
});
