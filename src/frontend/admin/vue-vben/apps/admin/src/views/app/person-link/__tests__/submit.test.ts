// 提交对应员工：找人、写原因、核对、提交和各种失败。只替换请求层、语言入口和传送容器。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { LINK_REASONS } from '#/api/composables/person-links';
import { bookEpoch } from '#/stores/book-epoch';

import LinkSubmit from '../link-submit.vue';
import { messages } from '../messages';
import { Backend, choose, drawer, editor, login, people } from './kit';

const net = vi.hoisted(() => ({ send: vi.fn() }));
vi.mock('#/transport/rest', () => ({
  requestApi: (input: unknown) => net.send(input),
}));
vi.mock('#/stores/password', () => ({ encryptPassword: vi.fn() }));
vi.mock('@vben/locales', async () => {
  const { locales } = await import('./kit');
  return locales();
});

const words = messages['zh-CN'];
let server: Backend;
let view: ReturnType<typeof panel>;
beforeEach(() => {
  login();
  server = new Backend();
  net.send.mockImplementation(server.send);
  server.on('editor', () => editor);
  server.on('candidates', () => ({ items: people, total: '5' }));
  server.on('submit', () => ({ id: '90100009', state: 'OPEN' }));
});
afterEach(() => {
  view?.unmount();
  bookEpoch.logout();
});

// 打开某个账号的提交页。
function panel(reason = '') {
  return mount(LinkSubmit, {
    attachTo: document.body,
    global: { stubs: { ADrawer: drawer } },
    props: { reason, userId: 12 },
  });
}
async function open(reason = '') {
  view = panel(reason);
  await flushPromises();
}
const find = (id: string) => view.find(`[data-testid="${id}"]`);
async function press(id: string) {
  await view.get(`[data-testid="${id}"]`).trigger('click');
  await flushPromises();
}
const rows = () => view.findAll('[data-testid="link-person"]');
// 第几位员工前面的单选。
const radio = (n: number) => rows()[n]?.get('input');
const reason = () =>
  view.get<HTMLTextAreaElement>('[data-testid="link-reason"]').element.value;
// 选第一位员工并写好原因。
async function fill(text = '入职后开通') {
  await radio(0)?.setValue(true);
  await view.get('[data-testid="link-reason"]').setValue(text);
}
// 停在核对页。
async function check() {
  await open();
  await fill();
  await press('link-next');
}
// 改从还没有档案的人里找。
async function other() {
  const button = view
    .findAll('.os-segment button')
    .find((v) => v.text().includes('还没有档案'));
  await button?.trigger('click');
  await flushPromises();
}
const disabled = (id: string) => find(id).attributes('disabled') !== undefined;
function close() {
  view.getComponent({ name: 'ADrawer' }).vm.$emit('close');
  return flushPromises();
}

describe('找员工', () => {
  it('打开后按显示名先找一次，条件放在正文里', async () => {
    await open();
    expect(server.bodies('candidates')).toEqual([
      { page: 1, pageSize: 20, query: '合成账号甲', source: 'ROSTER' },
    ]);
    for (const text of ['合成店员甲', 'HC001', '合成一店', '接待'])
      expect(rows()[0]?.text()).toContain(text);
    expect(view.html()).not.toContain('secret');
  });

  it('四种不能选的原因各有说明，选不中', async () => {
    await open();
    expect(radio(0)?.attributes('disabled')).toBeUndefined();
    for (const [n, key] of [
      'LINKED',
      'PENDING',
      'NAME_HIDDEN',
      'LINKED_DISABLED',
    ].entries()) {
      expect(radio(n + 1)?.attributes('disabled')).toBeDefined();
      expect(rows()[n + 1]?.text()).toContain(
        words.blocked[key as keyof typeof words.blocked],
      );
    }
    // 看不到姓名时明说，不留空。
    expect(rows()[3]?.text()).toContain('姓名看不到');
  });

  it('可以按姓名或工号再找，也可以改从还没有档案的人里找', async () => {
    await open();
    await view.get('[data-testid="link-query"]').setValue(' HC001 ');
    await press('link-search');
    expect(server.bodies('candidates').at(-1)).toMatchObject({
      query: 'HC001',
      source: 'ROSTER',
    });
    await other();
    expect(server.bodies('candidates').at(-1)).toMatchObject({
      source: 'LIST',
    });
  });

  it('没有花名册范围时说明原因，给出另一个来源', async () => {
    server.reject('candidates', { code: 403, reason: 'PERSON_LINK_ROSTER' });
    await open();
    expect(find('link-people-issue').text()).toContain(
      words.submit.PERSON_LINK_ROSTER,
    );
    expect(find('link-submit').exists()).toBe(true);
  });

  it('没有找到和没有读到分开说', async () => {
    server.once('candidates', () => ({}));
    await open();
    expect(find('link-people-empty').text()).toContain('没有找到');
    server.reject('candidates', new Error('network'));
    await press('link-search');
    expect(find('link-people-empty').exists()).toBe(false);
    expect(find('link-people-issue').text()).toContain('没有读到');
  });

  it('先找的结果晚到，不盖住后找的', async () => {
    await open();
    const release = server.hold('candidates', { items: people, total: '5' });
    await press('link-search');
    server.once('candidates', () => ({ items: [people[0]], total: '1' }));
    await other();
    release();
    await flushPromises();
    expect(rows()).toHaveLength(1);
  });
});

describe('提交', () => {
  it('缺员工或原因时说明，不进入核对', async () => {
    await open();
    await press('link-next');
    expect(find('link-problem').text()).toContain('选择一名员工');
    await radio(0)?.setValue(true);
    await press('link-next');
    expect(find('link-problem').text()).toContain('1 至 500 字');
    expect(find('link-check').exists()).toBe(false);
    // 补好以后，旧的提示马上收起。
    await view.get('[data-testid="link-reason"]').setValue('入职后开通');
    expect(find('link-problem').exists()).toBe(false);
  });

  it('首次对应：写明要另一位核对、现在都不变、名字不同，再提交', async () => {
    await check();
    const text = find('link-check').text();
    // 账号只在核对内容里写一次。
    expect(find('link-submit').text().split('sample-a')).toHaveLength(2);
    for (const part of [
      '合成账号甲',
      'sample-a',
      '合成店员甲',
      'HC001',
      '合成一店',
      '另一位系统管理员',
      '现在登录和权限都不变',
      '姓名不同',
      '2 份',
    ])
      expect(text).toContain(part);
    expect(server.bodies('submit')).toEqual([]);
    await press('link-send');
    expect(server.bodies('submit')).toEqual([
      {
        accountVersion: '7',
        reason: '入职后开通',
        ref: 'ref-secret-1',
        requestKey: expect.stringMatching(/^[\da-f-]{36}$/u),
        source: 'ROSTER',
        userId: 12,
      },
    ]);
    expect(find('link-done').text()).toContain('等另一位系统管理员核对');
    // 交出去以后不再留着原因和候选。
    expect(rows()).toHaveLength(0);
    await press('link-view');
    expect(view.emitted('view')).toHaveLength(1);
  });

  it('换人：标题、旧登录会结束、会收回的都写明', async () => {
    server.on('editor', () => ({
      ...editor,
      account: { ...editor.account, personKey: 'KEY-SECRET' },
    }));
    await check();
    expect(view.getComponent({ name: 'ReviewDrawer' }).props('title')).toBe(
      '换人',
    );
    const text = find('link-check').text();
    for (const part of ['旧登录会结束', '2 份', '委托', '单独授予'])
      expect(text).toContain(part);
    expect(view.html()).not.toContain('KEY-SECRET');
  });

  it('名字相同时不提示姓名不同', async () => {
    server.on('editor', () => ({
      ...editor,
      account: { ...editor.account, realname: '合成店员甲' },
    }));
    await check();
    expect(find('link-check').text()).not.toContain('姓名不同');
  });

  it('停用的账号说明先启用，不能提交', async () => {
    server.on('editor', () => ({
      ...editor,
      account: { ...editor.account, status: 'DISABLED' },
    }));
    await open();
    expect(find('link-stop').text()).toContain('启用');
    expect(find('link-next').exists()).toBe(false);
    expect(server.bodies('candidates')).toEqual([]);
  });

  it('连点只提交一次。没有收到结果时锁住内容，按同一个编号重试', async () => {
    await check();
    server.reject('submit', new Error('network'));
    const button = view.get('[data-testid="link-send"]');
    await Promise.all([button.trigger('click'), button.trigger('click')]);
    await flushPromises();
    expect(server.bodies('submit')).toHaveLength(1);
    expect(find('link-issue').text()).toContain('没有收到结果');
    expect(disabled('link-back')).toBe(true);
    // 重试时服务器明说没有改动，但前一次可能已经存下，仍然不能改内容。
    server.reject('submit', { code: 503, reason: 'PERSON_LINK_UNAVAILABLE' });
    await press('link-send');
    expect(disabled('link-back')).toBe(true);
    await press('link-send');
    const [one, two, three] = server.bodies('submit');
    expect(two).toEqual(one);
    expect(three).toEqual(one);
    expect(find('link-done').exists()).toBe(true);
  });

  it('明确没办成后，内容没改编号不变，改了换新的', async () => {
    await check();
    const error = { code: 503, reason: 'PERSON_LINK_UNAVAILABLE' };
    server.reject('submit', error);
    server.reject('submit', error);
    await press('link-send');
    await press('link-send');
    await press('link-back');
    await view.get('[data-testid="link-reason"]').setValue('换个说法');
    await press('link-next');
    await press('link-send');
    const keys = server
      .bodies('submit')
      .map((v) => 'requestKey' in v && v.requestKey);
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[0]);
  });
});

describe('失败原因', () => {
  // 需要重新选人的。
  const again = new Set([
    'PERSON_LINK_PENDING',
    'PERSON_LINK_PERSON',
    'PERSON_LINK_TAKEN',
  ]);
  const lost = new Set(['PERSON_LINK_FORBIDDEN', 'SESSION_INVALID']);

  it.each([...LINK_REASONS])('%s 有说明和下一步', async (code) => {
    await check();
    server.reject('submit', { code: 409, reason: code });
    await press('link-send');
    expect(find('link-issue').text()).toContain(words.submit[code]);
    expect(view.html()).not.toContain(code);
    expect(find('link-done').exists()).toBe(false);
    if (lost.has(code)) {
      expect(view.text()).not.toContain('合成店员甲');
      expect(view.find('[data-testid="link-reason"]').exists()).toBe(false);
      return;
    }
    if (again.has(code)) {
      // 回到找员工，原因还在，并且重新查过一次。
      expect(server.bodies('candidates')).toHaveLength(2);
      expect(view.findAll('input:checked')).toHaveLength(0);
      expect(reason()).toBe('入职后开通');
      return;
    }
    // 其余的停在原处或回到填写页，员工和原因都还在。
    if (find('link-back').exists()) await press('link-back');
    expect(reason()).toBe('入职后开通');
    expect(radio(0)?.element).toHaveProperty('checked', true);
  });

  it('账号有变化时重新读取，员工和原因还在，用新的版本提交', async () => {
    await check();
    server.reject('submit', { code: 409, reason: 'PERSON_LINK_ACCOUNT' });
    await press('link-send');
    server.on('editor', () => ({
      ...editor,
      account: { ...editor.account, version: '8' },
    }));
    await press('link-reread');
    await press('link-send');
    expect(server.bodies('submit').at(-1)).toMatchObject({
      accountVersion: '8',
      reason: '入职后开通',
      ref: 'ref-secret-1',
    });
  });

  it('已有待核申请时可以直接去看', async () => {
    await check();
    server.reject('submit', { code: 409, reason: 'PERSON_LINK_PENDING' });
    await press('link-send');
    await press('link-view');
    // 原因还没交出去，先问一次。
    expect(find('drawer-discard').exists()).toBe(true);
    await press('drawer-discard-confirm');
    expect(view.emitted('view')).toHaveLength(1);
  });

  it('账号没有读到时可以重新读取', async () => {
    server.reject('editor', new Error('network'));
    await open();
    expect(find('link-issue').text()).toContain('没有读到');
    await press('link-reread');
    expect(rows()).toHaveLength(5);
  });
});

describe('没有写明原因的失败', () => {
  it('缺内容和没办成的说明都滚到看得见的地方', async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    await open();
    await press('link-next');
    expect(scroll.mock.contexts.at(-1)).toBe(find('link-problem').element);
    await radio(0)?.setValue(true);
    await view.get('[data-testid="link-reason"]').setValue('入职后开通');
    await press('link-next');
    server.reject('submit', { code: 500 });
    await press('link-send');
    expect(scroll.mock.contexts.at(-1)).toBe(find('link-issue').element);
  });

  // 明确没办成的可以改，说不准的只能按原申请重试。
  it.each([
    [400, '不符合要求', false],
    [409, '内容已变化', false],
    [429, '按原申请重试', true],
    [500, '按原申请重试', true],
  ])('状态 %i：%s', async (code, text, locked) => {
    await check();
    server.reject('submit', { code });
    await press('link-send');
    expect(find('link-issue').text()).toContain(text);
    expect(disabled('link-back')).toBe(locked);
  });
});

describe('离开和换账套', () => {
  it('选了人或写了原因，关闭前先问，继续时内容还在', async () => {
    await open();
    await fill();
    await close();
    expect(find('drawer-discard').exists()).toBe(true);
    await press('drawer-continue');
    expect(reason()).toBe('入职后开通');
    await close();
    await press('drawer-discard-confirm');
    expect(view.emitted('close')).toHaveLength(1);
  });

  it('什么都没填或已经提交，直接关闭', async () => {
    await open();
    await close();
    expect(view.emitted('close')).toHaveLength(1);
    view.unmount();
    await check();
    await press('link-send');
    await close();
    expect(view.emitted('close')).toHaveLength(1);
  });

  it('没有收到结果时关闭，说明要先核对', async () => {
    await check();
    server.reject('submit', new Error('network'));
    await press('link-send');
    await close();
    expect(find('drawer-discard').text()).toContain('unknownTitle');
  });

  it('从用户详情带过来的原因先填好', async () => {
    await open('登记的本人');
    expect(reason()).toBe('登记的本人');
  });

  it.each(['editor', 'candidates', 'submit'])(
    '换账套后才返回的 %s 不显示，资料全部清掉',
    async (name) => {
      if (name === 'submit') await check();
      const value = {
        candidates: { items: people, total: '5' },
        editor,
        submit: { id: '90100009', state: 'OPEN' },
      }[name];
      const release = server.hold(name, value);
      await (name === 'submit' ? press('link-send') : open());
      choose('7');
      release();
      await flushPromises();
      expect(find('link-issue').text()).toContain('账套已切换');
      expect(find('link-done').exists()).toBe(false);
      expect(view.text()).not.toMatch(/合成店员|合成账号|HC001/u);
    },
  );
});

// 网址、浏览器存储和控制台里都不能有姓名、工号和原因。
it('姓名、工号和原因只在正文里', async () => {
  const logs = ['log', 'info', 'warn', 'error', 'debug'].map((name) =>
    vi.spyOn(console, name as 'log').mockImplementation(() => {}),
  );
  await check();
  server.reject('submit', { code: 409, reason: 'PERSON_LINK_TAKEN' });
  await press('link-send');
  const places = JSON.stringify([
    server.calls.map((v) => v.path),
    { ...localStorage },
    { ...sessionStorage },
    logs.map((v) => v.mock.calls),
    location.href,
  ]);
  expect(places).not.toMatch(/合成|HC00|入职|secret/u);
  for (const log of logs) log.mockRestore();
});
