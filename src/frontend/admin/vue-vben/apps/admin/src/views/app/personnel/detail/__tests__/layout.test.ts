// 挂载详情各块，核对定稿的层次：标题、左边任职、右边敏感资料、变动记录和基本资料。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import DetailDrawer from '../../detail-drawer.vue';

const lookup = vi.hoisted(() => vi.fn()); // 详情读取
const reveal = vi.hoisted(() => vi.fn()); // 点「查看」取完整内容
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    { template: '<div><slot name="extra"/><slot/><slot name="footer"/></div>' },
    { close: vi.fn(), open: vi.fn() },
  ],
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-labels')),
  onPersonnelClear: vi.fn(),
  personnelFailure: (error: { code: number }) => error.code,
  usePersonnel: () => ({
    roster: { DetailDaily: lookup, RevealDaily: reveal },
    verify: {},
  }),
}));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('../../shared', async () => {
  const masked = await import('../../shared/personnel-masked.vue');
  return {
    PersonnelMasked: masked.default,
    PersonnelPhoto: {
      props: ['label'],
      template: '<button>{{label}}</button>',
    },
    PersonnelState: {
      props: ['state'],
      template: '<section><slot v-if="state===\'ready\'"/></section>',
    },
  };
});

// 一位试用期已满的员工，有工资、证件和两条岗位记录。
const item = {
  actions: ['changePhone', 'requestCard', 'exit', 'regularize'],
  events: [
    { from: '2026-06-01', handler: '门店经办', kind: 'PRIMARY' },
    { from: '2026-01-02', kind: 'PRIMARY', lastDay: '2026-05-31' },
  ],
  fields: {
    date: '2026-01-02',
    name: '合成上级',
    phone: '+8613900000001',
    probationEnd: '2026-12-01',
    staffNo: '0008',
    status: 'PROBATION',
  },
  key: 'K1',
  masked: { 'identity.number': '0028', salary: '' },
  posts: [
    {
      fields: { position: 'P', store: 'S' },
      from: '2026-06-01',
      kind: 'PRIMARY',
      names: { position: '合成店员', store: '一店' },
    },
  ],
};

// 读到资料后再断言。
async function open(extra = {}) {
  lookup.mockResolvedValueOnce({
    items: [{ ...item, ...extra }],
    snapshot: 's',
  });
  const box = {
    props: ['danger', 'type'],
    template:
      '<button :data-type="type" :data-danger="danger"><slot/></button>',
  };
  const plain = { template: '<div><slot/></div>' };
  const view = mount(DetailDrawer, {
    attachTo: document.body,
    global: {
      stubs: {
        'a-button': box,
        'a-popconfirm': plain,
        'a-space': plain,
        'a-tab-pane': true,
        'a-tabs': plain,
      },
    },
    props: {
      query: { day: '2026-12-28', key: 'K1', snapshot: 's' },
      today: '2026-12-28',
    },
  });
  await vi.waitFor(() => expect(view.text()).toContain('合成上级'));
  return view;
}
const titles = (view: Awaited<ReturnType<typeof open>>, side: string) =>
  view.findAll(`${side} section h2`).map((title) => title.text());

it('标题在 header 里，写清姓名、岗位、状态和工号', async () => {
  const view = await open();
  const head = view.get('header.detail-head');
  expect(head.get('h2').text()).toBe('合成上级');
  for (const text of ['一店', '合成店员', 'personnel.status_PROBATION', '0008'])
    expect(head.text()).toContain(text);
  view.unmount();
});

it('左边是任职和岗位，右边依次是敏感资料、变动记录、基本资料', async () => {
  const view = await open();
  expect(titles(view, '.detail-main')).toEqual([
    'osRoster.work',
    'personnelDetail.posts',
  ]);
  expect(titles(view, 'aside')).toEqual([
    'osRoster.sensitive',
    'personnelDetail.events',
    'osRoster.facts',
  ]);
  const [sensitive, , facts] = view.findAll('aside section');
  // 打开时只有遮住的样子，点「查看」才在原来的位置显示完整内容。
  expect(sensitive?.text()).toContain('•••• 0028');
  expect(sensitive?.text()).toContain('••••••');
  expect(facts?.text()).toContain('+8613900000001');
  const full = { 'identity.number': '990000200002290028', salary: '6300.00' };
  for (const [key, value] of Object.entries(full)) {
    reveal.mockResolvedValueOnce({ item: key, value });
    const word = key === 'salary' ? 'salary' : 'identityNumber';
    await sensitive?.get(`button[aria-label$="${word}"]`).trigger('click');
  }
  await vi.waitFor(() => expect(sensitive?.text()).toContain('6,300.00'));
  expect(sensitive?.text()).toContain('990000200002290028');
  expect(facts?.text()).not.toContain('990000200002290028');
  view.unmount();
});

// 两家公司任职时写明工资是哪一家的，没有这一项就不写。
it('两家公司任职时写明工资属于哪家公司', async () => {
  const companies = { K1: '合成甲公司', K2: '合成乙公司' };
  const view = await open({ companies });
  const hint = 'osRoster.company:合成甲公司';
  expect(view.get('aside section').text()).toContain(hint);
  view.unmount();
  const masked = { 'identity.number': '0028' };
  const next = await open({ companies, masked });
  expect(next.text()).not.toContain('osRoster.company');
  next.unmount();
});

// 没有权限的内容后端不返回，整块不出现，也不写成没有记录。
it('没有返回敏感资料时整块不显示', async () => {
  const view = await open({
    actions: [],
    fields: { name: '合成上级' },
    masked: undefined,
  });
  expect(titles(view, 'aside')).not.toContain('osRoster.sensitive');
  expect(view.text()).not.toContain('osRoster.sensitive');
  view.unmount();
});

it('变动记录按返回的次序列出，说明不会覆盖以前的', async () => {
  const view = await open();
  const rows = view.findAll('ol li');
  expect(rows.map((row) => row.get('time').text())).toEqual([
    '2026-06-01',
    '2026-01-02',
  ]);
  expect(rows[0]?.text()).toContain('personnelDetail.handler:门店经办');
  expect(rows[1]?.text()).toContain('2026-05-31');
  expect(view.text()).toContain('osRoster.history');
  view.unmount();
});

it('试用期到期用留意提示，只有转正是主按钮，离职不用红色', async () => {
  const view = await open();
  expect(view.get('.os-notice-warn').text()).toBe('personnelDetail.due');
  const buttons = view.findAll('button');
  expect(buttons.filter((button) => button.attributes('data-danger'))).toEqual(
    [],
  );
  const main = buttons.filter(
    (one) => one.attributes('data-type') === 'primary',
  );
  expect(main.map((button) => button.text())).toEqual([
    'personnelDetail.regularize',
  ]);
  view.unmount();
});
