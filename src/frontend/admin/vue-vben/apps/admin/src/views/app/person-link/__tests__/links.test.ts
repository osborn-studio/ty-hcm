// 待核对应从入口、清单到通过、退回和撤回。挂载真实抽屉，只替换请求层、语言入口和传送容器。
import { flushPromises, mount } from '@vue/test-utils';
import { message } from 'ant-design-vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { LINK_REASONS } from '#/api/composables/person-links';
import { bookEpoch } from '#/stores/book-epoch';

import { timeLabel } from '../../access/direct';
import LinksEntry from '../links-entry.vue';
import { messages } from '../messages';
import { Backend, choose, drawer, first, login, second } from './kit';

const net = vi.hoisted(() => ({ send: vi.fn() }));
vi.mock('#/transport/rest', () => ({
  requestApi: (input: unknown) => net.send(input),
}));
vi.mock('@vben/locales', async () => {
  const { locales } = await import('./kit');
  return locales();
});

const done = vi.spyOn(message, 'success');
const words = messages['zh-CN'];
let server: Backend;
let view: ReturnType<typeof entry>;
beforeEach(() => {
  login();
  server = new Backend();
  net.send.mockImplementation(server.send);
  server.on('list', ({ path }) =>
    path.includes('view=DONE')
      ? { items: [], total: '0' }
      : { items: [first, second], total: '2' },
  );
  for (const [name, state] of [
    ['approve', 'APPROVED'],
    ['return', 'RETURNED'],
    ['withdraw', 'WITHDRAWN'],
  ] as const)
    server.on(name, ({ body }) => ({ id: body.id, state }));
});
afterEach(() => {
  view?.unmount();
  bookEpoch.logout();
});

// 每例只挂载一个入口。
function entry() {
  return mount(LinksEntry, {
    attachTo: document.body,
    global: { stubs: { ADrawer: drawer } },
  });
}
async function show() {
  view = entry();
  await flushPromises();
}
const find = (id: string) => view.find(`[data-testid="${id}"]`);
async function press(id: string) {
  await view.get(`[data-testid="${id}"]`).trigger('click');
  await flushPromises();
}
async function open() {
  await show();
  await press('links-open');
}
const rows = () => view.findAll('[data-testid="link-row"]');
// 点某一份申请里的按钮。
async function start(n: number, action: string) {
  await rows()[n]?.get(`[data-testid="link-${action}"]`).trigger('click');
  await flushPromises();
}
// 某一份申请里出现了哪些按钮。
function actions(n: number) {
  return ['approve', 'return', 'withdraw'].filter((name) =>
    rows()[n]?.find(`[data-testid="link-${name}"]`).exists(),
  );
}
// 切到待核或已处理。
async function look(label: string) {
  const button = view
    .findAll('.os-segment button')
    .find((v) => v.text().startsWith(label));
  await button?.trigger('click');
  await flushPromises();
}
const disabled = (id: string) => find(id).attributes('disabled') !== undefined;
function close() {
  view.getComponent({ name: 'ADrawer' }).vm.$emit('close');
  return flushPromises();
}
// 页面不出现编号、版本和选择凭据。
function expectNoKeys() {
  expect(view.html()).not.toMatch(/901000|secret|BIND|ROSTER/u);
}

describe('入口', () => {
  it.each([
    ['没有资格', { code: 403, reason: 'PERSON_LINK_FORBIDDEN' }],
    ['后端还没有上线', { code: 404 }],
    ['断网，权限没有确认', new Error('network')],
  ])('%s时不显示', async (_, error) => {
    server.reject('list', error);
    await show();
    expect(view.text()).toBe('');
  });

  // 刚登录时，顶部还在核实选了哪个账套，用户页可能先打开。
  it('账套核实以前先等，核实以后不用刷新就显示', async () => {
    vi.useFakeTimers({ toFake: ['clearInterval', 'setInterval'] });
    try {
      bookEpoch.login();
      await show();
      await vi.advanceTimersByTimeAsync(1000);
      expect(server.calls).toEqual([]);
      bookEpoch.history().decide(['6'], '6', false, false);
      await vi.advanceTimersByTimeAsync(1000);
      await flushPromises();
      expect(find('links-open').text()).toContain('2');
      // 问到以后不再重复问，离开页面后也不留计时。
      await vi.advanceTimersByTimeAsync(5000);
      expect(server.bodies('list')).toHaveLength(1);
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });

  it('账套没有核实就离开页面，不再等', async () => {
    vi.useFakeTimers({ toFake: ['clearInterval', 'setInterval'] });
    try {
      bookEpoch.login();
      await show();
      view.unmount();
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });

  it('显示待核数量，只问数量，不取资料', async () => {
    await show();
    expect(find('links-open').text()).toMatch(/^待核对应\s*2$/u);
    expect(server.bodies('list')).toEqual([
      { page: '1', pageSize: '1', view: 'OPEN' },
    ]);
  });

  it('没有待核时只写文字，打开后说明没有', async () => {
    server.on('list', () => ({}));
    await open();
    expect(find('links-open').text()).toBe('待核对应');
    expect(find('links-empty').text()).toContain('现在没有待核');
  });

  it('看已处理时，入口上的待核数量不变', async () => {
    const closed = {
      ...first,
      canApprove: undefined,
      canReturn: undefined,
      reviewer: '核对管理员',
      reviewedAt: '2027-01-01T03:00:00Z',
      reviewReason: '选错了人',
      state: 'RETURNED',
    };
    server.on('list', ({ path }) =>
      path.includes('DONE')
        ? { items: [closed], total: '31' }
        : { items: [first, second], total: '2' },
    );
    await open();
    await look('已处理');
    expect(server.bodies('list').at(-1)).toMatchObject({ view: 'DONE' });
    for (const text of [
      '已退回',
      '核对管理员',
      '选错了人',
      timeLabel(closed.reviewedAt),
    ])
      expect(rows()[0]?.text()).toContain(text);
    expect(actions(0)).toEqual([]);
    expect(find('links-open').text()).toMatch(/2$/u);
  });
});

describe('清单', () => {
  it('写明账号、员工、首次还是换人、原来是谁、影响、提交人和原因', async () => {
    await open();
    for (const text of [
      '合成店员甲',
      'sample-a',
      'HC001',
      '合成一店',
      '接待',
      '首次对应',
      '2 份授权',
      '1 份委托',
      '提交管理员',
      '入职后开通',
      timeLabel(first.submittedAt),
    ])
      expect(rows()[0]?.text()).toContain(text);
    for (const text of ['换人', '合成店员旧', '3 份授权', '姓名不同'])
      expect(rows()[1]?.text()).toContain(text);
    expect(rows()[0]?.text()).not.toContain('姓名不同');
    expectNoKeys();
  });

  it('员工不在本人范围内时写明看不到，不写成没有', async () => {
    const row = {
      ...first,
      blocked: 'PERSON_LINK_ROSTER',
      canApprove: false,
      employee: undefined,
    };
    server.on('list', () => ({ items: [row], total: '1' }));
    await open();
    expect(rows()[0]?.text()).toContain('看不到这名员工');
    expect(rows()[0]?.text()).toContain(words.reason.PERSON_LINK_ROSTER);
    // 退回不要求看得到员工。
    expect(actions(0)).toEqual(['return']);
  });

  // 三种身份：另一位管理员、提交人、员工本人。
  it.each([
    ['另一位管理员', {}, ['approve', 'return']],
    [
      '提交人',
      {
        blocked: 'PERSON_LINK_SAME_PERSON',
        canApprove: false,
        canReturn: false,
        canWithdraw: true,
      },
      ['withdraw'],
    ],
    [
      '员工本人',
      { blocked: 'PERSON_LINK_SAME_PERSON', canApprove: false },
      ['return'],
    ],
  ])('%s只看到自己能做的事', async (_, flags, expected) => {
    server.on('list', () => ({ items: [{ ...first, ...flags }], total: '1' }));
    await open();
    expect(actions(0)).toEqual(expected);
  });

  it('提交人看自己的申请，写明要由另一位系统管理员核对', async () => {
    const mine = {
      ...first,
      blocked: 'PERSON_LINK_SAME_PERSON',
      canApprove: false,
      canReturn: false,
      canWithdraw: true,
    };
    server.on('list', () => ({ items: [mine], total: '1' }));
    await open();
    expect(rows()[0]?.text()).toContain('你提交的');
    expect(rows()[0]?.text()).toContain('另一位系统管理员');
  });

  it('每个不能通过的原因都写明怎么办', async () => {
    for (const blocked of LINK_REASONS) {
      const row = { ...first, blocked, canApprove: false };
      server.on('list', () => ({ items: [row], total: '1' }));
      await open();
      expect(rows()[0]?.text()).toContain(words.reason[blocked]);
      expect(rows()[0]?.html()).not.toContain(blocked);
      view.unmount();
    }
  });

  it('超过一页时可以翻页，最后一页办空后回到前一页', async () => {
    server.on('list', ({ path }) => ({
      items: path.includes('page=3') ? [] : [first],
      total: path.includes('pageSize=1&') ? '41' : '40',
    }));
    await open();
    view.getComponent({ name: 'APagination' }).vm.$emit('change', 3);
    await flushPromises();
    expect(server.bodies('list').map((v) => 'page' in v && v.page)).toEqual([
      '1',
      '1',
      '3',
      '2',
    ]);
    expect(rows()).toHaveLength(1);
  });
});

describe('通过', () => {
  it('先核对再提交，带回看到的版本，办完重新读取', async () => {
    await open();
    await start(0, 'approve');
    for (const text of ['合成店员甲', 'HC001', '2 份授权', '旧登录'])
      expect(find('link-decision').text()).toContain(text);
    expect(find('link-accept').exists()).toBe(false);
    expect(server.bodies('approve')).toEqual([]);
    server.on('list', () => ({ items: [second], total: '1' }));
    await press('link-confirm');
    expect(server.bodies('approve')).toEqual([
      { acceptNameDifference: false, id: '90100001', revision: 'rev-secret-1' },
    ]);
    expect(done).toHaveBeenCalledOnce();
    expect(rows()).toHaveLength(1);
    expect(find('links-open').text()).toMatch(/1$/u);
  });

  it('姓名不同要先勾选确认', async () => {
    await open();
    await start(1, 'approve');
    await press('link-confirm');
    expect(server.bodies('approve')).toEqual([]);
    expect(find('link-problem').text()).toContain('先勾选');
    // 补好以后，旧的提示马上收起。
    await view.get('[data-testid="link-accept"]').setValue(true);
    expect(find('link-problem').exists()).toBe(false);
    await press('link-confirm');
    expect(server.bodies('approve')).toEqual([
      { acceptNameDifference: true, id: '90100002', revision: 'rev-secret-2' },
    ]);
  });

  it('核对期间姓名变了，补出勾选，不用重新打开', async () => {
    await open();
    await start(0, 'approve');
    server.reject('approve', { code: 409, reason: 'PERSON_LINK_NAME' });
    await press('link-confirm');
    expect(find('links-issue').text()).toContain('勾选');
    await view.get('[data-testid="link-accept"]').setValue(true);
    await press('link-confirm');
    expect(server.bodies('approve').at(-1)).toMatchObject({
      acceptNameDifference: true,
    });
  });

  it('接口没给通过的权限，就算名字都对也没有按钮', async () => {
    const row = { ...first, canApprove: false, canReturn: false };
    server.on('list', () => ({ items: [row], total: '1' }));
    await open();
    expect(actions(0)).toEqual([]);
  });

  it('连点只提交一次，没有收到结果时按原请求重试', async () => {
    await open();
    await start(0, 'approve');
    server.reject('approve', new Error('network'));
    const button = view.get('[data-testid="link-confirm"]');
    await Promise.all([button.trigger('click'), button.trigger('click')]);
    await flushPromises();
    expect(server.bodies('approve')).toHaveLength(1);
    expect(find('links-issue').text()).toContain('没有收到结果');
    expect(disabled('link-back')).toBe(true);
    await press('link-confirm');
    const [sent, again] = server.bodies('approve');
    expect(again).toEqual(sent);
    expect(done).toHaveBeenCalledOnce();
  });
});

describe('退回和撤回', () => {
  // 小屏上说明在按钮上方，可能滚出去看不到，像点了没有反应。
  it('缺内容和没办成的说明都滚到看得见的地方，再点一次也一样', async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    await open();
    await start(0, 'return');
    await press('link-confirm');
    await press('link-confirm');
    expect(scroll).toHaveBeenCalledTimes(2);
    expect(scroll.mock.contexts.at(-1)).toBe(find('link-problem').element);
    await view.get('[data-testid="link-return-reason"]').setValue('选错了人');
    server.reject('return', { code: 503, reason: 'PERSON_LINK_UNAVAILABLE' });
    await press('link-confirm');
    expect(scroll.mock.contexts.at(-1)).toBe(find('links-issue').element);
  });

  it('退回必须写原因，空白和超过 500 字都不提交', async () => {
    await open();
    await start(0, 'return');
    for (const text of ['', '  ', '字'.repeat(501)]) {
      await view.get('[data-testid="link-return-reason"]').setValue(text);
      await press('link-confirm');
      expect(find('link-problem').text()).toContain('1 至 500 字');
    }
    expect(server.bodies('return')).toEqual([]);
    await view.get('[data-testid="link-return-reason"]').setValue(' 选错了人 ');
    expect(find('link-problem').exists()).toBe(false);
    await press('link-confirm');
    expect(server.bodies('return')).toEqual([
      { id: '90100001', reason: '选错了人' },
    ]);
  });

  it('撤回先确认，只提交编号', async () => {
    const mine = { ...first, canApprove: false, canReturn: false };
    server.on('list', () => ({
      items: [{ ...mine, canWithdraw: true }],
      total: '1',
    }));
    await open();
    await start(0, 'withdraw');
    expect(server.bodies('withdraw')).toEqual([]);
    expect(find('link-decision').text()).toContain('重新提交');
    await press('link-confirm');
    expect(server.bodies('withdraw')).toEqual([{ id: '90100001' }]);
  });
});

describe('失败原因', () => {
  // 退出清屏的、留在原处的，其余都要重新读取清单。
  const lost = new Set(['PERSON_LINK_FORBIDDEN', 'SESSION_INVALID']);
  const kept = new Set([
    'PERSON_LINK_INVALID',
    'PERSON_LINK_NAME',
    'PERSON_LINK_UNAVAILABLE',
  ]);

  it.each([...LINK_REASONS])('%s 有说明和下一步', async (reason) => {
    await open();
    await start(0, 'return');
    await view.get('[data-testid="link-return-reason"]').setValue('选错了人');
    server.reject('return', { code: 409, reason });
    await press('link-confirm');
    expect(find('links-issue').text()).toContain(words.reason[reason]);
    expect(done).not.toHaveBeenCalled();
    if (lost.has(reason)) {
      expect(rows()).toHaveLength(0);
      expect(view.text()).not.toContain('合成店员甲');
    } else if (kept.has(reason)) {
      // 填的内容还在，可以改了再交。
      const box = view.get<HTMLTextAreaElement>(
        '[data-testid="link-return-reason"]',
      );
      expect(box.element.value).toBe('选错了人');
      expect(disabled('link-back')).toBe(false);
    } else {
      expect(find('link-decision').exists()).toBe(false);
      expect(rows()).toHaveLength(2);
      expect(server.bodies('list')).toHaveLength(3);
    }
  });
});

describe('离开和换账套', () => {
  async function fill() {
    await open();
    await start(0, 'return');
    await view.get('[data-testid="link-return-reason"]').setValue('选错了人');
  }
  // 关闭、返回和重新读取都会丢掉已填的原因。
  async function leave(way: string) {
    if (way === '关闭') return close();
    await press(way === '返回' ? 'link-back' : 'links-refresh');
  }

  it.each(['关闭', '返回', '重新读取'])('%s前先问一次', async (way) => {
    await fill();
    await leave(way);
    expect(find('drawer-discard').exists()).toBe(true);
    await press('drawer-continue');
    const box = view.get<HTMLTextAreaElement>(
      '[data-testid="link-return-reason"]',
    );
    expect(box.element.value).toBe('选错了人');
    await leave(way);
    await press('drawer-discard-confirm');
    expect(find('link-decision').exists()).toBe(false);
    expect(find('links-drawer').exists()).toBe(way !== '关闭');
  });

  it('没有填写时直接离开，再打开回到待核', async () => {
    await open();
    await look('已处理');
    await close();
    expect(find('links-drawer').exists()).toBe(false);
    expect(view.emitted('saved')).toBeUndefined();
    await press('links-open');
    expect(server.bodies('list').at(-1)).toMatchObject({ view: 'OPEN' });
  });

  it('换账套后才返回的清单不显示，旧申请也不能再提交', async () => {
    await show();
    const release = server.hold('list', { items: [first], total: '1' });
    await press('links-open');
    choose('7');
    release();
    await flushPromises();
    expect(rows()).toHaveLength(0);
    expect(find('links-issue').text()).toContain('账套已切换');
    expect(view.text()).not.toContain('合成店员甲');
  });

  it('提交后换了账套，不提示成功，资料清掉', async () => {
    await open();
    await start(0, 'approve');
    const release = server.hold('approve', { id: '90100001' });
    await press('link-confirm');
    choose('7');
    release();
    await flushPromises();
    expect(done).not.toHaveBeenCalled();
    expect(view.text()).not.toContain('合成店员甲');
  });

  it('办过以后关闭，通知用户页重新读取', async () => {
    await open();
    await start(0, 'approve');
    await press('link-confirm');
    await close();
    expect(view.emitted('saved')).toHaveLength(1);
  });
});

it('中英文逐条对应，十六个原因两处都有', () => {
  // 展开成一行一条，键名和占位都要相同。
  function flat(value: object, prefix = ''): string[] {
    return Object.entries(value).flatMap(([key, v]) =>
      typeof v === 'string'
        ? [`${prefix}${key} ${(v.match(/\{\w+\}/gu) ?? []).sort().join(' ')}`]
        : flat(v, `${prefix}${key}.`),
    );
  }
  expect(flat(messages['en-US'])).toEqual(flat(messages['zh-CN']));
  for (const words of Object.values(messages))
    for (const group of [words.reason, words.submit]) {
      const texts = LINK_REASONS.map((reason) => group[reason]);
      expect(new Set(texts).size).toBe(16);
      expect(texts.every((v) => v && v.length > 10)).toBe(true);
    }
});
