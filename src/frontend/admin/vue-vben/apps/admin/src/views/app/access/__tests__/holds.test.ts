// 待核授权从入口、清单到核准和放弃，挂载真实抽屉，只替换网络、语言入口和传送容器。
import { flushPromises, mount } from '@vue/test-utils';
import { message } from 'ant-design-vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import { messages } from '../hold-messages';
import HoldsEntry from '../holds-entry.vue';

const api = vi.hoisted(() => ({
  ListGrantHolds: vi.fn(),
  ApproveGrantHold: vi.fn(),
  DropGrantHold: vi.fn(),
  GetAllocation: vi.fn(),
  ReadAccess: vi.fn(),
  listDirectory: vi.fn(),
}));
vi.mock('#/api/client', () => ({
  hcmApiClient: {
    enterpriseAccess: api,
    grantHoldReview: api,
    hcmPlatform: api,
  },
}));
vi.mock('#/api/composables/directory', () => api);
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({
    locale: { value: 'zh-CN' },
    t: (key: keyof (typeof messages)['zh-CN']) => messages['zh-CN'][key] ?? key,
  }),
}));

// 发起人 8、受让人 12 和 13、当前登录的另一位管理员 21。
const people = [
  { id: 8, realname: '发起管理员', username: 'first' },
  { id: 12, realname: '合成店长', username: 'lead' },
  { id: 13, realname: '合成专员', username: 'staff' },
  { id: 21, realname: '核准管理员', username: 'second' },
];
const scoped = {
  id: '90100001',
  initiator: 8,
  userId: 12,
  kind: 'ASSIGNMENT',
  createdAt: '2027-01-01T02:00:00Z',
  lone: false,
  jobs: [
    { id: '70100031', company: '合成一公司' },
    { id: '70100032', company: '合成二公司' },
  ],
  scope: {
    action: 'ASSIGN',
    roleId: 4004,
    userId: 12,
    from: '',
    until: '2099-12-01T10:00:00Z',
    reason: '门店排班需要',
    choices: [
      {
        itemId: 'item-secret-key',
        objectIds: ['object-secret-a', 'object-secret-b'],
        dateFrom: '2099-01-02',
        dateTo: '2099-11-30',
      },
    ],
  },
};
const direct = {
  id: '90100002',
  initiator: 8,
  userId: 13,
  kind: 'DIRECT',
  createdAt: '2027-01-01T03:00:00Z',
  lone: false,
  jobs: [],
  direct: {
    action: 'GRANT',
    userId: 13,
    itemId: 'item-secret-key',
    objectId: 'object-secret-a',
    from: '2099-03-01T01:00:00Z',
    until: '2099-06-01T01:00:00Z',
    dateFrom: '2099-03-02',
    dateTo: '2099-05-31',
    reason: '临时代班',
  },
};
// 同一份核准目录，角色范围与个人授权各按自己的接口读取。
const items = [
  {
    id: 'item-secret-key',
    name: '排班查看',
    limit: ['object-secret-a', 'object-secret-b'],
    objects: [
      { id: 'object-secret-a', name: '一店' },
      { id: 'object-secret-b', name: '二店' },
    ],
  },
];
const allocation = {
  roleId: 4004,
  userId: 12,
  roleName: '门店店长',
  assigned: false,
  items,
  context: { bookId: '6', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
};
const panel = {
  userId: 13,
  bookId: '6',
  guardVersion: '77',
  revision: 'r1',
  timeZone: 'Asia/Shanghai',
  catalog: { bookId: '6', items },
};

// 保留真实选账代次，模拟切换时重新登录一次选择。
function choose(book: string) {
  bookEpoch.begin();
  bookEpoch.finish(book);
}
const done = vi.spyOn(message, 'success');
const failed = vi.spyOn(message, 'error');
beforeEach(() => {
  vi.resetAllMocks();
  bookEpoch.login();
  choose('6');
  api.ListGrantHolds.mockResolvedValue({ items: [scoped, direct] });
  api.listDirectory.mockResolvedValue({ items: people });
  api.GetAllocation.mockResolvedValue(allocation);
  api.ReadAccess.mockResolvedValue(panel);
  api.ApproveGrantHold.mockResolvedValue({ id: '90100001', grantId: '5' });
  api.DropGrantHold.mockResolvedValue({ id: '90100001', grantId: '0' });
});

// 每例只挂载一个入口，结束时清理登录代次。
let view: ReturnType<typeof entry>;
function entry(actor = 21) {
  return mount(HoldsEntry, {
    props: { actor },
    attachTo: document.body,
    global: {
      stubs: {
        ADrawer: {
          emits: ['close'],
          name: 'ADrawer',
          template: '<div><slot /></div>',
        },
      },
    },
  });
}
async function show(actor = 21) {
  view = entry(actor);
  await flushPromises();
}
async function open(actor = 21) {
  await show(actor);
  await press('holds-open');
}
afterEach(() => {
  view?.unmount();
  bookEpoch.logout();
});

// 按控件标识操作，不访问组件内部状态。
function find(id: string) {
  return view.find(`[data-testid="${id}"]`);
}
async function press(id: string) {
  await view.get(`[data-testid="${id}"]`).trigger('click');
  await flushPromises();
}
function rows() {
  return view.findAll('[data-testid="hold-row"]');
}
async function start(n: number, action: 'approve' | 'drop') {
  await rows()[n]?.get(`[data-testid="hold-${action}"]`).trigger('click');
  await flushPromises();
}
// 单选的标识在外层，多选的标识在输入框上，统一取原生输入框。
function choice(id: string) {
  const box = view.get(`[data-testid="${id}"]`);
  return box.element.matches('input') ? box : box.get('input');
}
async function pick(id: string) {
  await choice(id).setValue(true);
}
// 清单和确认区都不得出现任何内部编号。
function expectNoKeys() {
  for (const key of ['901000', '701000', 'secret', '4004'])
    expect(view.html()).not.toContain(key);
}

describe('入口', () => {
  it('服务端拒绝查看时不显示，也不弹错误', async () => {
    api.ListGrantHolds.mockRejectedValue({
      code: 403,
      reason: 'SCOPE_FORBIDDEN',
    });
    await show();
    expect(find('holds-open').exists()).toBe(false);
    expect(view.text()).toBe('');
    expect(failed).not.toHaveBeenCalled();
  });

  it('有未处理的申请时显示数量，没有时只显示文字', async () => {
    await show();
    expect(find('holds-open').text()).toMatch(/^待核授权\s*2$/u);
    // 入口只查数量，打开后才读取名称。
    expect(api.listDirectory).not.toHaveBeenCalled();
    view.unmount();
    api.ListGrantHolds.mockResolvedValue({});
    await show();
    expect(find('holds-open').text()).toBe('待核授权');
    await press('holds-open');
    expect(find('holds-empty').text()).toContain('没有待核的授权');
  });

  // 没有得到服务端允许之前，不能让其他人看到入口。
  it.each([
    ['断网', new Error('network')],
    ['服务暂不可用', { code: 503 }],
  ])('首次读取%s时权限未确认，不显示入口', async (_, error) => {
    api.ListGrantHolds.mockRejectedValue(error);
    await show();
    expect(view.text()).toBe('');
  });

  it('已确认可以查看后暂时读取不到，保留入口并可重新读取', async () => {
    await show();
    api.ListGrantHolds.mockRejectedValue(new Error('network'));
    await press('holds-open');
    expect(find('holds-issue').text()).toContain('暂时无法读取');
    api.ListGrantHolds.mockResolvedValue({ items: [scoped] });
    await press('holds-refresh');
    expect(rows()).toHaveLength(1);
    expect(find('holds-issue').exists()).toBe(false);
  });
});

it('打开时已失权，不显示任何申请，关闭后入口也撤下', async () => {
  await show();
  api.ListGrantHolds.mockRejectedValue({ code: 403 });
  await press('holds-open');
  expect(rows()).toHaveLength(0);
  expect(find('holds-empty').exists()).toBe(false);
  expect(find('holds-issue').text()).toContain('不能办理');
  view.getComponent({ name: 'HoldsDrawer' }).vm.$emit('close');
  await flushPromises();
  expect(view.text()).toBe('');
  expect(view.emitted('saved')).toBeUndefined();
});

describe('清单', () => {
  it('写明给谁、角色或事项、对象、起止日期和申请人', async () => {
    await open();
    const [first, second] = rows().map((row) => row.text());
    for (const text of [
      '合成店长',
      '门店店长',
      '排班查看',
      '一店',
      '二店',
      '2099-01-02',
      '2099-11-30',
      '核准后立即生效',
      '2099-12-01 18:00:00',
      '发起管理员',
      '2027-01-01 10:00:00',
    ])
      expect(first).toContain(text);
    for (const text of [
      '合成专员',
      '个人授权',
      '排班查看',
      '一店',
      '2099-03-01 09:00:00',
      '2099-06-01 09:00:00',
      '2099-03-02',
      '2099-05-31',
      '2027-01-01 11:00:00',
    ])
      expect(second).toContain(text);
    expect(second).not.toContain('二店');
    expectNoKeys();
  });

  it('同一个人同一角色的多份申请只读取一次名称', async () => {
    api.ListGrantHolds.mockResolvedValue({
      items: [scoped, { ...scoped, id: '90100003' }, direct],
    });
    await open();
    expect(rows()).toHaveLength(3);
    expect(api.GetAllocation).toHaveBeenCalledOnce();
    expect(api.ReadAccess).toHaveBeenCalledOnce();
    expect(api.listDirectory).toHaveBeenCalledOnce();
  });

  it.each([
    ['角色范围', () => api.GetAllocation.mockRejectedValue({ code: 404 })],
    ['名册', () => api.listDirectory.mockRejectedValue({ code: 503 })],
    [
      '对象重名',
      () =>
        api.GetAllocation.mockResolvedValue({
          ...allocation,
          items: [
            {
              ...items[0],
              objects: items[0]?.objects.map((v) => ({ ...v, name: '一店' })),
            },
          ],
        }),
    ],
    [
      '其他账套的资料',
      () =>
        api.GetAllocation.mockResolvedValue({
          ...allocation,
          context: { ...allocation.context, bookId: '7' },
        }),
    ],
  ])('%s读取不到时写明名称无法显示，不能核准', async (_, broken) => {
    api.ListGrantHolds.mockResolvedValue({ items: [scoped] });
    broken();
    await open();
    expect(rows()[0]?.text()).toContain('名称暂时无法显示');
    expectNoKeys();
    const button = rows()[0]?.get('[data-testid="hold-approve"]');
    expect(button?.attributes('disabled')).toBeDefined();
    // 放弃不授予权限，仍可办理。
    expect(
      rows()[0]?.get('[data-testid="hold-drop"]').attributes('disabled'),
    ).toBeUndefined();
  });

  it.each([
    [
      '没有另一位管理员能核准',
      { ...scoped, lone: true },
      21,
      '现在没有另一位系统管理员能核准这份申请',
    ],
    ['本人是申请人', scoped, 8, '这份申请是你提交的'],
    ['本人是受让人', scoped, 12, '这份授权是给你的'],
  ])('%s时不能核准并说明原因', async (_, row, actor, reason) => {
    api.ListGrantHolds.mockResolvedValue({ items: [row] });
    await open(actor);
    expect(rows()[0]?.text()).toContain(reason);
    expect(
      rows()[0]?.get('[data-testid="hold-approve"]').attributes('disabled'),
    ).toBeDefined();
  });
});

describe('核准', () => {
  // 填写核准件编号并选择独立授权，停在确认页。
  async function review(proof = 'APPROVAL-2027/01') {
    await open();
    await start(0, 'approve');
    await view.get('[data-testid="hold-proof"]').setValue(proof);
    await pick('hold-independent');
    await press('hold-next');
  }

  it('两种依据初始都不选，各自写明离职时的结果，缺项不能继续', async () => {
    await open();
    await start(0, 'approve');
    for (const id of ['hold-independent', 'hold-work'])
      expect((choice(id).element as HTMLInputElement).checked).toBe(false);
    expect(find('hold-approval').text()).toContain('离职时不会自动收回');
    expect(find('hold-approval').text()).toContain('工作全部结束后');
    await press('hold-next');
    expect(find('hold-problem').text()).toContain('核准件编号');
    await view.get('[data-testid="hold-proof"]').setValue('核准 01');
    await press('hold-next');
    expect(find('hold-problem').text()).toContain('核准件编号');
    await view.get('[data-testid="hold-proof"]').setValue('A-1');
    await press('hold-next');
    expect(find('hold-problem').text()).toContain('选择一种依据');
    await pick('hold-work');
    await press('hold-next');
    expect(find('hold-problem').text()).toContain('至少选择一份工作');
    expect(find('hold-review').exists()).toBe(false);
    expect(api.ApproveGrantHold).not.toHaveBeenCalled();
  });

  it('独立授权先核对完整范围，确认后只提交申请、受让人和依据', async () => {
    await review();
    for (const text of [
      '合成店长',
      '门店店长',
      '排班查看',
      '一店',
      '二店',
      '2099-01-02',
      '2099-12-01 18:00:00',
      'APPROVAL-2027/01',
      '独立授权',
      '离职时不会自动收回',
      '门店排班需要',
    ])
      expect(find('hold-review').text()).toContain(text);
    expectNoKeys();
    expect(api.ApproveGrantHold).not.toHaveBeenCalled();
    api.ListGrantHolds.mockResolvedValue({ items: [direct] });
    await press('hold-confirm');
    expect(api.ApproveGrantHold.mock.calls).toEqual([
      [
        {
          id: '90100001',
          userId: 12,
          proof: 'APPROVAL-2027/01',
          independent: true,
          jobs: undefined,
        },
      ],
    ]);
    // 办结后回到重新读取的清单。
    expect(done).toHaveBeenCalledOnce();
    expect(rows()).toHaveLength(1);
    expect(find('hold-review').exists()).toBe(false);
  });

  it('可以选择多份工作，确认页列出公司名称', async () => {
    await open();
    await start(0, 'approve');
    await view.get('[data-testid="hold-proof"]').setValue('A-1');
    await pick('hold-work');
    await pick('hold-job-0');
    await pick('hold-job-1');
    await press('hold-next');
    expect(find('hold-review').text()).toContain('合成一公司');
    expect(find('hold-review').text()).toContain('合成二公司');
    expect(find('hold-review').text()).toContain('工作全部结束后');
    expectNoKeys();
    await press('hold-confirm');
    expect(api.ApproveGrantHold).toHaveBeenCalledWith({
      id: '90100001',
      userId: 12,
      proof: 'A-1',
      independent: undefined,
      jobs: ['70100031', '70100032'],
    });
  });

  it('改选独立授权后不再带上之前勾选的工作', async () => {
    await open();
    await start(0, 'approve');
    await view.get('[data-testid="hold-proof"]').setValue('A-1');
    await pick('hold-work');
    await pick('hold-job-0');
    await pick('hold-independent');
    await press('hold-next');
    expect(find('hold-review').text()).not.toContain('合成一公司');
    await press('hold-confirm');
    expect(api.ApproveGrantHold).toHaveBeenCalledWith(
      expect.objectContaining({ independent: true, jobs: undefined }),
    );
  });

  it('没有可用的工作时说明原因，该项不能选', async () => {
    await open();
    await start(1, 'approve');
    expect(find('hold-approval').text()).toContain('没有可以选择的工作');
    expect(choice('hold-work').attributes('disabled')).toBeDefined();
  });

  it('公司没有名称的工作不能选，也不显示编号', async () => {
    api.ListGrantHolds.mockResolvedValue({
      items: [
        { ...scoped, jobs: [{ id: '70100031', company: '' }, scoped.jobs[1]] },
      ],
    });
    await open();
    await start(0, 'approve');
    await pick('hold-work');
    expect(choice('hold-job-0').attributes('disabled')).toBeDefined();
    expect(choice('hold-job-1').attributes('disabled')).toBeUndefined();
    expect(find('hold-approval').text()).toContain('名称暂时无法显示');
    expectNoKeys();
  });

  it('已有该角色时说明原来的范围会被替换', async () => {
    api.GetAllocation.mockResolvedValue({ ...allocation, assigned: true });
    await review();
    expect(find('hold-review').text()).toContain('原来的范围不再保留');
  });

  it('网络中断后只能按原请求重试，重复点击不会重复提交', async () => {
    await review();
    api.ApproveGrantHold.mockRejectedValueOnce(new Error('network'));
    const button = view.get('[data-testid="hold-confirm"]');
    await Promise.all([button.trigger('click'), button.trigger('click')]);
    await flushPromises();
    expect(api.ApproveGrantHold).toHaveBeenCalledOnce();
    expect(find('holds-issue').text()).toContain('按原申请重试');
    expect(
      view.get('[data-testid="hold-back"]').attributes('disabled'),
    ).toBeDefined();
    await press('hold-confirm');
    expect(api.ApproveGrantHold.mock.calls[1]).toEqual(
      api.ApproveGrantHold.mock.calls[0],
    );
    expect(done).toHaveBeenCalledOnce();
  });

  it('409 说明内容已变化并重新读取清单', async () => {
    await review();
    api.ApproveGrantHold.mockRejectedValueOnce({ code: 409 });
    api.ListGrantHolds.mockResolvedValue({ items: [direct] });
    await press('hold-confirm');
    expect(find('holds-issue').text()).toContain('内容已变化');
    expect(rows()).toHaveLength(1);
    expect(find('hold-review').exists()).toBe(false);
    expect(done).not.toHaveBeenCalled();
  });

  it.each([
    ['401', { code: 401 }],
    ['403', { code: 403 }],
    // 登录失效由请求层处理后抛出，只有标记，没有数字状态码。
    [
      '登录失效',
      Object.assign(new Error('Authentication required'), {
        __handledByAuthInterceptor: true,
      }),
    ],
  ])('%s 时清掉已有内容', async (_, error) => {
    await review();
    api.ApproveGrantHold.mockRejectedValueOnce(error);
    await press('hold-confirm');
    expect(rows()).toHaveLength(0);
    expect(find('hold-review').exists()).toBe(false);
    expect(view.text()).not.toContain('合成店长');
    expect(find('holds-issue').text()).toContain('不能办理');
  });

  it('编号被服务端拒绝时回到填写页，保留已填内容', async () => {
    await review();
    api.ApproveGrantHold.mockRejectedValueOnce({ code: 400 });
    await press('hold-confirm');
    expect(find('holds-issue').text()).toContain('核对');
    expect(
      (view.get('[data-testid="hold-proof"]').element as HTMLInputElement)
        .value,
    ).toBe('APPROVAL-2027/01');
  });
});

describe('填写中离开', () => {
  const proof = () =>
    view.get<HTMLInputElement>('[data-testid="hold-proof"]').element.value;
  // 关闭、返回和重新读取都会清掉填写内容。
  async function leave(way: string) {
    if (way === '关闭') {
      view.getComponent({ name: 'ADrawer' }).vm.$emit('close');
      return flushPromises();
    }
    await press(way === '返回' ? 'hold-back' : 'holds-refresh');
  }
  async function fill() {
    await open();
    await start(0, 'approve');
    await view.get('[data-testid="hold-proof"]').setValue('A-1');
  }

  it.each(['关闭', '返回', '重新读取'])(
    '%s前先询问，继续编辑时内容还在，放弃后才离开',
    async (way) => {
      await fill();
      api.ListGrantHolds.mockClear();
      await leave(way);
      expect(find('drawer-discard').exists()).toBe(true);
      await press('drawer-continue');
      expect(find('drawer-discard').exists()).toBe(false);
      expect(proof()).toBe('A-1');
      expect(api.ListGrantHolds).not.toHaveBeenCalled();
      await leave(way);
      await press('drawer-discard-confirm');
      expect(find('hold-approval').exists()).toBe(false);
      expect(find('holds-drawer').exists()).toBe(way !== '关闭');
      expect(api.ListGrantHolds).toHaveBeenCalledTimes(
        way === '重新读取' ? 1 : 0,
      );
      expect(api.ApproveGrantHold).not.toHaveBeenCalled();
    },
  );

  it('只选了依据也算填过内容', async () => {
    await open();
    await start(0, 'approve');
    await pick('hold-work');
    await leave('关闭');
    expect(find('drawer-discard').exists()).toBe(true);
  });

  it('核对页返回修改不询问，已填内容还在', async () => {
    await fill();
    await pick('hold-independent');
    await press('hold-next');
    await press('hold-back');
    expect(find('drawer-discard').exists()).toBe(false);
    expect(proof()).toBe('A-1');
  });

  it('没有填写时直接离开', async () => {
    await open();
    await start(0, 'approve');
    await leave('返回');
    expect(rows()).toHaveLength(2);
    await leave('关闭');
    expect(find('holds-drawer').exists()).toBe(false);
  });

  it('提交后没有收到结果，关闭前说明要先核对', async () => {
    await open();
    await start(1, 'drop');
    api.DropGrantHold.mockRejectedValueOnce(new Error('network'));
    await press('hold-drop-confirm');
    await leave('关闭');
    expect(find('drawer-discard').text()).toContain('unknownTitle');
    await press('drawer-discard-confirm');
    expect(find('holds-drawer').exists()).toBe(false);
  });
});

describe('放弃', () => {
  it('二次确认写明后果，返回时不提交', async () => {
    await open();
    await start(0, 'drop');
    expect(find('hold-drop-review').text()).toContain('不能再核准');
    expect(find('hold-drop-review').text()).toContain('重新申请');
    expect(find('hold-drop-review').text()).toContain('合成店长');
    await press('hold-back');
    expect(api.DropGrantHold).not.toHaveBeenCalled();
    expect(rows()).toHaveLength(2);
    await start(0, 'drop');
    await press('hold-drop-confirm');
    expect(api.DropGrantHold.mock.calls).toEqual([[{ id: '90100001' }]]);
    expect(done).toHaveBeenCalledOnce();
    expect(api.ApproveGrantHold).not.toHaveBeenCalled();
  });

  it('网络中断后按原请求重试', async () => {
    await open();
    await start(1, 'drop');
    api.DropGrantHold.mockRejectedValueOnce(new Error('network'));
    await press('hold-drop-confirm');
    expect(find('holds-issue').text()).toContain('按原申请重试');
    await press('hold-drop-confirm');
    expect(api.DropGrantHold.mock.calls).toEqual([
      [{ id: '90100002' }],
      [{ id: '90100002' }],
    ]);
  });
});

describe('切换账套和离开', () => {
  // 让指定请求停在途中，切换后才返回。
  function pause(call: ReturnType<typeof vi.fn>, value: unknown) {
    let finish!: () => void;
    call.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = () => resolve(value);
        }),
    );
    return () => finish();
  }

  it.each([
    ['清单', () => pause(api.ListGrantHolds, { items: [scoped] })],
    ['名称', () => pause(api.GetAllocation, allocation)],
  ])('切换账套后，迟到的%s不能回填', async (_, hold) => {
    await show();
    const finish = hold();
    await press('holds-open');
    choose('7');
    finish();
    await flushPromises();
    expect(rows()).toHaveLength(0);
    expect(view.text()).not.toContain('合成店长');
    expect(find('holds-issue').text()).toContain('账套已切换');
  });

  it('同一登录内续期不算切换账套', async () => {
    await show();
    const finish = pause(api.ListGrantHolds, { items: [scoped] });
    await press('holds-open');
    bookEpoch.rotate();
    finish();
    await flushPromises();
    expect(rows()).toHaveLength(1);
  });

  it('清单读出后换过账套，不能再提交原申请', async () => {
    await open();
    await start(0, 'drop');
    choose('7');
    await press('hold-drop-confirm');
    expect(api.DropGrantHold).not.toHaveBeenCalled();
    expect(rows()).toHaveLength(0);
    expect(find('holds-issue').text()).toContain('账套已切换');
  });

  it('切换账套后，迟到的核准结果不提示成功', async () => {
    await open();
    await start(0, 'approve');
    await view.get('[data-testid="hold-proof"]').setValue('A-1');
    await pick('hold-independent');
    await press('hold-next');
    const finish = pause(api.ApproveGrantHold, { id: '90100001' });
    await press('hold-confirm');
    choose('7');
    finish();
    await flushPromises();
    expect(done).not.toHaveBeenCalled();
    expect(view.text()).not.toContain('合成店长');
    expect(find('holds-issue').text()).toContain('账套已切换');
  });

  it('关闭后迟到的清单不再打开，办理过时通知目录页回读', async () => {
    await open();
    await start(0, 'drop');
    await press('hold-drop-confirm');
    const finish = pause(api.ListGrantHolds, { items: [scoped] });
    await press('holds-refresh');
    view.getComponent({ name: 'HoldsDrawer' }).vm.$emit('close');
    await flushPromises();
    finish();
    await flushPromises();
    expect(find('holds-drawer').exists()).toBe(false);
    expect(view.emitted('saved')).toHaveLength(1);
  });
});

it('中英文文案逐条对应', () => {
  expect(Object.keys(messages['en-US'])).toEqual(
    Object.keys(messages['zh-CN']),
  );
});
