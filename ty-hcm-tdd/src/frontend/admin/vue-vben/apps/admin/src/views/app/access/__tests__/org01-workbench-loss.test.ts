// 用真实工作台父子组件验证失权告警不会随异步重读和子树重挂丢失。
import { flushPromises, mount } from '@vue/test-utils';
import { Alert, Button, Empty } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import Workbench from '../../workbench/index.vue';

const api = vi.hoisted(() => ({
  ListMyAccess: vi.fn(),
  UseAccess: vi.fn(),
  load: vi.fn(),
  mine: vi.fn(),
  reselect: vi.fn(),
  select: vi.fn(),
  WorkflowDesk: vi.fn(),
  WorkflowDetail: vi.fn(),
}));
const book = { id: '8', name: '账套甲' };
const grantedBook = { items: [book], selectedId: '8' };
// 实际会话钩子保留，只有服务边界和整页跳转使用替身。
vi.mock('#/api/composables/books', () => ({
  listBooks: api.load,
  openBook: vi.fn(),
}));
vi.mock('#/stores/switch-book', () => ({
  reselectBook: api.reselect,
  switchBook: api.select,
}));
vi.mock('#/api/client', () => ({
  hcmApiClient: { enterpriseAccess: api, enterpriseWorkflow: api },
}));
vi.mock('#/api', () => ({
  useHcmAllocations: () => ({ mine: { mutateAsync: api.mine } }),
}));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<div><slot /></div>' },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessCodes: ['hcm:books:enabled'],
    accessMenus: [],
  }),
  useUserStore: () => ({ userInfo: { id: 7, realname: '测试人员' } }),
}));
vi.mock('@vben/utils', () => ({ findMenuByPath: () => undefined }));
const readable = { id: 'a', title: '可读事项', download: false };
const other = { id: 'b', title: '其他获准事项', download: false };
const denied = {
  decision: { allowed: false, reason: 'NO_COMPLETE_GRANT', auditId: '' },
  text: '拒绝正文',
};

// 挂载实际工作台、本人范围和受控事项组件。
async function page() {
  const view = mount(Workbench, {
    global: {
      components: { AAlert: Alert, AButton: Button, AEmpty: Empty },
      stubs: { RouterLink: true },
    },
  });
  await flushPromises();
  return view;
}

beforeEach(() => {
  vi.clearAllMocks();
  bookEpoch.login();
  api.load.mockResolvedValue(grantedBook);
  api.ListMyAccess.mockResolvedValue({ cases: [readable, other], total: '2' });
  api.mine.mockResolvedValue({ items: [], total: '0' });
  api.WorkflowDesk.mockResolvedValue({ bookId: '8', pending: '0' });
});

afterEach(() => {
  vi.useRealTimers();
  bookEpoch.logout();
  vi.restoreAllMocks();
});

it('200 拒绝后父层重读和子树重挂仍保留原因，旧项不从缓存恢复', async () => {
  api.UseAccess.mockResolvedValue(denied);
  const view = await page();
  await view.get('[data-testid="use-case"]').trigger('click');
  api.ListMyAccess.mockResolvedValue({ cases: [other], total: '1' });
  await flushPromises();
  await flushPromises();

  expect(api.load).toHaveBeenCalledTimes(2);
  expect(view.get('[data-testid="workbench-notice"]').text()).toContain('lost');
  expect(view.text()).not.toContain('拒绝正文');
  expect(view.text()).not.toContain(readable.title);
  expect(view.text()).toContain(other.title);
  view.unmount();
});

it('缺审计回执不展示正文且按单项失权复核', async () => {
  api.UseAccess.mockResolvedValue({
    decision: { allowed: true, reason: 'ALLOWED', auditId: '' },
    text: '不应展示',
  });
  const view = await page();
  await view.get('[data-testid="use-case"]').trigger('click');
  await flushPromises();

  expect(view.text()).not.toContain('不应展示');
  expect(view.get('[data-testid="workbench-notice"]').text()).toContain('lost');
  expect(api.UseAccess).toHaveBeenCalledWith({ caseId: 'a' });
  view.unmount();
});

it('范围 403 由父层保持权限变化原因并复核候选', async () => {
  // 限制模拟连续拒绝，避免错误实现永久重挂。
  api.mine
    .mockRejectedValueOnce({ code: 403 })
    .mockRejectedValueOnce({ code: 403 });
  const view = await page();
  await flushPromises();

  expect(view.get('[data-testid="workbench-notice"]').text()).toContain(
    'changed',
  );
  expect(api.load).toHaveBeenCalledTimes(2);
  view.unmount();
});

it('到期事件由父层清旧正文并重挂三区，不自动调用事项', async () => {
  api.UseAccess.mockResolvedValue({
    decision: { allowed: true, reason: 'ALLOWED', auditId: '99' },
    text: '到期前正文',
  });
  const view = await page();
  await view.get('[data-testid="use-case"]').trigger('click');
  await flushPromises();
  expect(view.text()).toContain('到期前正文');

  view
    .findComponent({ name: 'HcmPersonalScopes' })
    .vm.$emit('expiry', { bookId: '8', generation: 1 });
  await flushPromises();
  await flushPromises();

  expect(api.load).toHaveBeenCalledTimes(2);
  expect(view.text()).not.toContain('到期前正文');
  expect(api.UseAccess).toHaveBeenCalledOnce();
  expect(api.ListMyAccess.mock.calls.length).toBeGreaterThan(1);
  view.unmount();
});

it('本人授权范围先于可办事项和流程区', async () => {
  const view = await page();
  const html = view.html();
  const personal = html.indexOf('hcm.personal.title');
  const access = html.indexOf('data-testid="my-access"');
  expect(personal).toBeGreaterThanOrEqual(0);
  expect(personal).toBeLessThan(access);
  view.unmount();
});

it('重复聚焦只读案例，不自动调用事项或选账写', async () => {
  const view = await page();
  api.load.mockClear();
  window.dispatchEvent(new Event('focus'));
  window.dispatchEvent(new Event('focus'));
  await flushPromises();

  expect(api.ListMyAccess.mock.calls.length).toBeGreaterThan(1);
  expect(api.UseAccess).not.toHaveBeenCalled();
  expect(api.load).not.toHaveBeenCalled();
  view.unmount();
});

// 拒绝后的矛盾列表不得再次露出被拒绝对象或按钮。
it.each([403, 404])('拒绝 %i 后重复候选不恢复，其他项有效', async (code) => {
  api.UseAccess.mockRejectedValueOnce({ code });
  const view = await page();
  await view.get('[data-testid=use-case]').trigger('click');
  await flushPromises();
  expect(api.load).toHaveBeenCalledTimes(2);
  expect(view.get('[data-testid=workbench-notice]').text()).toContain('lost');
  expect(view.text()).not.toContain(readable.title);
  expect(view.text()).toContain(other.title);
  view.unmount();
});
// 复核完成只能由发生拒绝的区确认。
it('同账持续拒绝只自动重读一次，其他区先成功不清告警', async () => {
  api.mine
    .mockRejectedValueOnce({ code: 403 })
    .mockRejectedValueOnce({ code: 403 });
  const view = await page();
  expect(api.load).toHaveBeenCalledTimes(2);
  expect(api.mine).toHaveBeenCalledTimes(2);
  let done!: (v: object) => void;
  api.mine.mockReturnValueOnce(
    new Promise((r) => {
      done = r;
    }),
  );
  await view.get('[data-testid=workbench-review]').trigger('click');
  await flushPromises();
  expect(view.text()).toContain('changed');
  done({});
  await flushPromises();
  expect(view.find('[data-testid=workbench-notice]').exists()).toBe(false);
  view.unmount();
});
// 重选路径必须经过真实的候选归约。
it.each([{ items: [] }, { items: [{ id: '9', name: '乙' }] }])(
  '失效后清区并转选账，不执行选择 %#',
  async ({ items }) => {
    api.mine.mockRejectedValueOnce({ code: 403 });
    api.load
      .mockResolvedValueOnce(grantedBook)
      .mockResolvedValueOnce({ items, mustReselect: true });
    const view = await page();
    expect(api.reselect).toHaveBeenCalledOnce();
    expect(api.select).not.toHaveBeenCalled();
    expect(view.find('[data-testid=my-access]').exists()).toBe(false);
    expect(view.text()).toContain('changed');
    view.unmount();
  },
);
// 读取失败和等待中必须立即撤销旧的组合空态。
it.each(['my-access-refresh', 'work-refresh'])(
  '局部刷新 %s 撤销旧空态',
  async (testId) => {
    api.ListMyAccess.mockResolvedValue({});
    const view = await page();
    expect(view.find('[data-testid=workbench-empty]').exists()).toBe(true);
    const request =
      testId === 'work-refresh' ? api.WorkflowDesk : api.ListMyAccess;
    let fail!: (e: unknown) => void;
    request.mockReturnValueOnce(
      new Promise((_, reject) => {
        fail = reject;
      }),
    );
    await view.get(`[data-testid=${testId}]`).trigger('click');
    expect(view.find('[data-testid=workbench-empty]').exists()).toBe(false);
    fail({ code: 503 });
    await flushPromises();
    expect(view.find('[data-testid=workbench-empty]').exists()).toBe(false);
    expect(view.text()).toContain('failed');
    view.unmount();
  },
);

// 旧实例重复到期必须只触发一次，最新实例的首个代次仍有效。
it('到期清空详情且每区只重查一次，不接收跨账或旧代次事件', async () => {
  const view = await page();
  const first = view.findComponent({ name: 'HcmPersonalScopes' }).vm;
  const tick = { bookId: '8', generation: 1 };
  first.$emit('expiry', { ...tick, bookId: '9' });
  await flushPromises();
  expect(api.mine).toHaveBeenCalledTimes(1);
  first.$emit('expiry', tick);
  first.$emit('expiry', tick);
  await flushPromises();
  expect(api.mine).toHaveBeenCalledTimes(2);
  first.$emit('expiry', tick);
  view.findComponent({ name: 'HcmPersonalScopes' }).vm.$emit('expiry', tick);
  await flushPromises();
  for (const read of [api.mine, api.WorkflowDesk, api.ListMyAccess, api.load])
    expect(read).toHaveBeenCalledTimes(3);
  expect(api.UseAccess).not.toHaveBeenCalled();
  view.unmount();
});
// 真实子组件定时器与父层同时存在时，不允许子层再查第二次。
it('服务端截止触发三区各一次，清查看正文和流程详情', async () => {
  vi.useFakeTimers({
    toFake: ['setTimeout', 'clearTimeout', 'Date', 'performance'],
  });
  const context = {
    bookId: '8',
    timeZone: 'Asia/Shanghai',
    evaluatedAt: '2026-12-30T00:00:00Z',
  };
  const row = {
    roleId: '1',
    itemId: 'view',
    objectId: 'a',
    until: '2026-12-30T00:00:01Z',
  };
  api.mine.mockResolvedValueOnce({ context, items: [row], total: '1' });
  const item = { caseId: '7', title: '合成审批', actions: ['APPROVE'] };
  api.WorkflowDesk.mockResolvedValueOnce({
    bookId: '8',
    pending: '1',
    items: [item],
  });
  api.WorkflowDetail.mockResolvedValue({
    item,
    form: { organization: { name: '审批前' } },
  });
  api.UseAccess.mockResolvedValue({
    decision: { allowed: true, reason: 'ALLOWED', auditId: '7' },
    text: '此前正文',
  });
  const view = await page();
  await view.get('[data-testid=use-case]').trigger('click');
  await view.get('[data-testid=work-open-7]').trigger('click');
  await flushPromises();
  expect(view.text()).toContain('此前正文');
  expect(view.find('[data-testid=work-detail]').exists()).toBe(true);
  await vi.advanceTimersByTimeAsync(1000);
  await flushPromises();
  for (const read of [api.mine, api.WorkflowDesk, api.ListMyAccess])
    expect(read).toHaveBeenCalledTimes(2);
  expect(view.text()).not.toContain('此前正文');
  expect(view.find('[data-testid=work-detail]').exists()).toBe(false);
  expect(api.WorkflowDetail).toHaveBeenCalledOnce();
  view.unmount();
});
// 候选加载失败时不允许沿用任何旧操作。
it('账套故障阻断业务，复核恢复', async () => {
  bookEpoch.history().start('8');
  api.load.mockRejectedValueOnce({ code: 503 });
  const view = await page();
  expect(view.text()).toContain('retry');
  expect(api.mine).not.toHaveBeenCalled();
  await view.get('[data-testid=workbench-review]').trigger('click');
  await flushPromises();
  expect(api.mine).toHaveBeenCalledOnce();
  view.unmount();
});
// 服务端明确不允许，或无法核实审计回执，不能生成任何本地文件。
it.each([
  { allowed: false, reason: 'ALLOWED', auditId: '1' },
  { allowed: true, reason: 'DENIED', auditId: '2' },
  { allowed: true, reason: 'ALLOWED', auditId: ' ' },
])('下载逐次验证三项条件 %#', async (decision) => {
  api.ListMyAccess.mockResolvedValue({
    cases: [{ ...readable, download: true }],
  });
  api.UseAccess.mockResolvedValue({
    decision,
    content: 'YWJj',
    filename: 'test.txt',
  });
  const view = await page();
  await view.get('[data-testid=download-case]').trigger('click');
  await flushPromises();
  expect(view.text()).toContain('lost');
  expect(view.text()).not.toContain(readable.title);
  expect(view.find('[data-testid=download-case]').exists()).toBe(false);
  view.unmount();
});
// 非法数据不得被解释为空集。
it.each([
  { cases: null },
  { total: '3' },
  { cases: [{ title: 'x' }] },
  { cases: [], total: '00' },
])('异常案例响应显示故障 %#', async (data) => {
  api.ListMyAccess.mockResolvedValue(data);
  const view = await page();
  expect(view.text()).toContain('failed');
  expect(view.find('[data-testid=workbench-empty]').exists()).toBe(false);
  view.unmount();
});

// 失败的主动复核属于本次读取，不能让后续自动聚焦冒充本人确认。
it('主动复核失败后聚焦成功，原告警仍持续', async () => {
  api.mine
    .mockRejectedValueOnce({ code: 403 })
    .mockRejectedValueOnce({ code: 403 });
  const view = await page();
  api.mine.mockRejectedValueOnce({ code: 503 });
  await view.get('[data-testid=workbench-review]').trigger('click');
  await flushPromises();
  expect(view.text()).toContain('changed');
  window.dispatchEvent(new Event('focus'));
  await flushPromises();
  expect(view.find('[data-testid=workbench-notice]').exists()).toBe(true);
  view.unmount();
});

// 连续聚焦、可见和点击刷新不得叠加同一代次的请求。
it('重挂后范围在途时合并聚焦、可见和手动刷新', async () => {
  const view = await page();
  let finish!: (v: object) => void;
  api.mine.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  await view.get('[data-testid=personal-refresh]').trigger('click');
  window.dispatchEvent(new Event('focus'));
  document.dispatchEvent(new Event('visibilitychange'));
  await flushPromises();
  finish({});
  await flushPromises();
  expect(api.mine).toHaveBeenCalledTimes(2);
  view.unmount();
});

// 首次核对后，单项拒绝及父层自动重读不得提前清掉告警。
it('重新进入同账工作台仍保留被拒事项和原因', async () => {
  api.UseAccess.mockRejectedValueOnce({ code: 403 });
  const first = await page();
  await first.get('[data-testid=use-case]').trigger('click');
  await flushPromises();
  first.unmount();
  const view = await page();
  expect(view.text()).toContain('lost');
  expect(view.text()).not.toContain(readable.title);
  view.unmount();
});

// 复核时分别控制失败区和范围区完成顺序，确保重入时恢复真实拒绝来源。
it.each([
  ['ListMyAccess', true],
  ['ListMyAccess', false],
  ['WorkflowDesk', true],
  ['WorkflowDesk', false],
] as const)(
  '列表拒绝后同账重进仅该区复核成功才能解除 %s %s',
  async (name, scopeFirst) => {
    const request = api[name];
    request.mockRejectedValueOnce({ code: 403 });
    const first = await page();
    expect(first.text()).toContain('changed');
    first.unmount();
    request.mockRejectedValueOnce({ code: 503 });
    const view = await page();
    let finish!: () => void;
    if (scopeFirst) {
      request.mockImplementationOnce(
        () =>
          new Promise((_, reject) => {
            // 保留异步拒绝时机和服务端错误码。
            const failure = Object.assign(new Error('服务暂不可用'), {
              code: 503,
            });
            finish = () => reject(failure);
          }),
      );
    } else {
      request.mockRejectedValueOnce({ code: 503 });
      api.mine.mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finish = () => resolve({ items: [], total: '0' });
          }),
      );
    }
    const notice = '[data-testid=workbench-notice]';
    await view.get('[data-testid=workbench-review]').trigger('click');
    await flushPromises();
    expect(view.get(notice).text()).toContain('changed');
    finish();
    await flushPromises();
    expect(view.get(notice).text()).toContain('changed');
    await view.get('[data-testid=workbench-review]').trigger('click');
    await flushPromises();
    expect(view.find('[data-testid=workbench-notice]').exists()).toBe(false);
    view.unmount();
  },
);

// 本人回读和已获权流程均只取当前账套。
function currentScope(
  bookId = '8',
  timeZone = 'Asia/Shanghai',
  until = '2026-12-30T02:00:00Z',
) {
  return {
    context: { bookId, timeZone, evaluatedAt: '2026-12-30T00:00:00Z' },
    items: [{ itemId: 'view', objectId: 'a', until }],
    total: '1',
  };
}

it.each([true, false])(
  '同账双源时区矛盾撤回已显示的截止，范围先到 %s',
  async (scopeFirst) => {
    const scope = currentScope();
    const desk = { bookId: '8', pending: '0', zone: 'America/New_York' };
    api.mine.mockResolvedValue(scope);
    api.WorkflowDesk.mockResolvedValue(desk);
    let finish!: () => void;
    const last = scopeFirst ? api.WorkflowDesk : api.mine;
    last.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = () => resolve(scopeFirst ? desk : scope);
        }),
    );
    const view = await page();
    if (scopeFirst) expect(view.text()).toContain('2026-12-30 10:00:00');
    finish();
    await flushPromises();
    await flushPromises();
    expect(view.text()).toContain('hcm.personal.timeZone');
    expect(view.find('[data-personal=until]').exists()).toBe(false);
    expect(view.text()).toContain(readable.title);
    expect(api.mine).toHaveBeenCalledTimes(2);
    expect(api.WorkflowDesk).toHaveBeenCalledTimes(2);
    expect(api.UseAccess).not.toHaveBeenCalled();
    expect(api.select).not.toHaveBeenCalled();
    view.unmount();
  },
);

it.each(['Asia/Shanghai', undefined])(
  '来源相符或只有本人时区可正常展示 %s',
  async (zone) => {
    api.mine.mockResolvedValue(currentScope());
    api.WorkflowDesk.mockResolvedValue({ bookId: '8', pending: '0', zone });
    const view = await page();
    expect(view.text()).toContain('2026-12-30 10:00:00');
    expect(view.text()).not.toContain('hcm.personal.timeZone');
    expect(api.mine).toHaveBeenCalledOnce();
    view.unmount();
  },
);

it.each(['', 'Bad/Zone'])('缺源或非法时区不得推算本人截止 %s', async (zone) => {
  api.mine.mockResolvedValue(currentScope('8', zone));
  const view = await page();
  expect(view.text()).toContain('hcm.personal.timeZone');
  expect(view.find('[data-personal=until]').exists()).toBe(false);
  expect(api.mine).toHaveBeenCalledTimes(2);
  view.unmount();
});

it('切账后拒绝原因与迟到的旧账流程时区均不得进入新账', async () => {
  api.ListMyAccess.mockRejectedValueOnce({ code: 403 });
  let finish!: () => void;
  api.WorkflowDesk.mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = () =>
          resolve({ bookId: '8', pending: '0', zone: 'America/New_York' });
      }),
  );
  const first = await page();
  expect(first.text()).toContain('changed');
  first.unmount();
  bookEpoch.begin();
  bookEpoch.finish('9');
  api.load.mockResolvedValue({
    items: [{ id: '9', name: '账套乙' }],
    selectedId: '9',
  });
  api.mine.mockResolvedValue(currentScope('9'));
  api.WorkflowDesk.mockResolvedValue({ bookId: '9', pending: '0' });
  const view = await page();
  finish();
  await flushPromises();
  expect(view.text()).toContain('账套乙');
  expect(view.find('[data-testid=workbench-notice]').exists()).toBe(false);
  expect(view.text()).toContain('2026-12-30 10:00:00');
  expect(view.text()).not.toContain('hcm.personal.timeZone');
  view.unmount();
});

// 原范围到期前只刷新本人区，第二次读取不得取消其他分区的截止保护。
it.each(['pending', 'failed', 'empty'])(
  '局部刷新后按原期限清正文和下载 %s',
  async (mode) => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'performance'] });
    const scope = currentScope('8', 'Asia/Shanghai', '2026-12-30T00:00:01Z');
    api.mine.mockResolvedValueOnce(scope);
    api.ListMyAccess.mockResolvedValueOnce({
      cases: [readable, { ...other, download: true }],
      total: '2',
    }).mockResolvedValue({ cases: [], total: '0' });
    api.UseAccess.mockResolvedValue({
      decision: { allowed: true, reason: 'ALLOWED', auditId: '1' },
      text: '旧数据',
    });
    const view = await page();
    await view.get('[data-testid=use-case]').trigger('click');
    await flushPromises();
    expect(view.text()).toContain('旧数据');
    expect(view.find('[data-testid=download-case]').exists()).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    let finish: (() => void) | undefined;
    if (mode === 'failed') api.mine.mockRejectedValueOnce({ code: 503 });
    if (mode === 'pending')
      api.mine.mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finish = () => resolve(scope);
          }),
      );
    await view.get('[data-testid=personal-refresh]').trigger('click');
    await flushPromises();
    await vi.advanceTimersByTimeAsync(500);
    await flushPromises();
    finish?.();
    await flushPromises();
    expect(view.text()).not.toContain('旧数据');
    expect(view.find('[data-testid=download-case]').exists()).toBe(false);
    expect(view.find('[data-personal=row]').exists()).toBe(false);
    expect(api.ListMyAccess).toHaveBeenCalledTimes(2);
    expect(api.WorkflowDesk).toHaveBeenCalledTimes(2);
    expect(api.UseAccess).toHaveBeenCalledOnce();
    view.unmount();
  },
);

// 传输时间不得把一秒的授权延长至一秒八。
it('迟到的本人响应扣除在途等待', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'performance'] });
  const scope = currentScope('8', 'Asia/Shanghai', '2026-12-30T00:00:01Z');
  api.mine.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        setTimeout(() => resolve(scope), 800);
      }),
  );
  const view = await page();
  await vi.advanceTimersByTimeAsync(800);
  await flushPromises();
  expect(view.find('[data-personal=row]').exists()).toBe(true);
  await vi.advanceTimersByTimeAsync(200);
  await flushPromises();
  expect(api.mine).toHaveBeenCalledTimes(2);
  expect(api.WorkflowDesk).toHaveBeenCalledTimes(2);
  expect(api.UseAccess).not.toHaveBeenCalled();
  view.unmount();
});
