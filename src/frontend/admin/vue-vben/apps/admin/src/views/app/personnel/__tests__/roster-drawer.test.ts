// 挂载导出抽屉并使用实际请求号管理，网络不访问真实人员信息。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import ExportDrawer from '../export-drawer.vue';

const history = vi.hoisted(() => vi.fn()); // 本人历史
const service = vi.hoisted(() => ({
  ListDaily: vi.fn(), // 同一快照预览
  ExportDaily: vi.fn(), // 导出受理
  PersonnelExportProgress: vi.fn(), // 按请求号查询
}));
const notice = vi.hoisted(() => vi.fn());
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  usePersonnel: () => ({
    roster: {
      ...service,
      PersonnelExportProgress: (input: { history?: boolean }) =>
        input.history ? history(input) : service.PersonnelExportProgress(input),
    },
  }),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({
  Modal: { error: notice, confirm: notice },
  notification: { warning: notice, error: notice },
}));
vi.mock('../shared', () => ({ PersonnelState: { template: '<div/>' } }));
// 用实际开合回调触发预览。
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: (options: { onOpenChange: (open: boolean) => void }) => [
    { template: '<div><slot/><footer><slot name="footer"/></footer></div>' },
    {
      open: () => options.onOpenChange(true),
      close: () => options.onOpenChange(false),
    },
  ],
}));

// 合成预览、提交超时与进度回查。
function responses() {
  history.mockResolvedValue({ items: [], timeZone: 'Asia/Shanghai' });
  service.ListDaily.mockResolvedValue({
    snapshot: 's',
    items: [{ fields: { name: '示例甲', staffNo: '0008' } }],
    total: 1,
  });
  service.ExportDaily.mockRejectedValueOnce(new Error('无响应'));
  service.PersonnelExportProgress.mockResolvedValueOnce({
    state: 'FAILED',
    requestId: 'r',
  });
}

// 只展示允许导出的列。
function mount() {
  responses();
  const query = { tab: 'ACTIVE', size: 20, page: 1, snapshot: 's' };
  const app = createApp(ExportDrawer, {
    query,
    allowed: ['name', 'bank.number'],
    total: 1,
    download: false,
    conditions: '',
  });
  app.config.globalProperties.$t = (key: string) => key;
  app.component('a-button', { template: '<button><slot/></button>' });
  app.component('a-space', { template: '<div><slot/></div>' });
  app.component('a-tag', { template: '<span><slot/></span>' });
  const host = document.createElement('div');
  const view = app.mount(host) as unknown as { open: () => void };
  view.open();
  return { app, host };
}

// 请求结果未知时不再提交，回查必须使用原号。
it('导出超时后再次点击只查原申请，预览不含姓名和未授权列', async () => {
  const { app, host } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('0008'));
  expect(host.textContent).not.toContain('示例甲');
  expect(host.querySelectorAll('input')).toHaveLength(1);
  const action = host.querySelector('footer button:last-child');
  action?.dispatchEvent(new Event('click'));
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelRoster.check'),
  );
  action?.dispatchEvent(new Event('click'));
  await vi.waitFor(() =>
    expect(service.PersonnelExportProgress).toHaveBeenCalledOnce(),
  );
  expect(service.ExportDaily).toHaveBeenCalledOnce();
  const requestId = service.ExportDaily.mock.calls[0]?.[0]?.requestId;
  expect(requestId).toEqual(expect.any(String));
  expect(service.PersonnelExportProgress).toHaveBeenCalledWith({ requestId });
  app.unmount();
});

// 后端已剔除部分授权列时也要说明可缩小范围，不能显示受限列名。
it('部分门店可读时提示缩小范围且不提供受限列', async () => {
  service.ListDaily.mockResolvedValueOnce({
    snapshot: 's',
    total: 2,
    partialExportFields: ['staffNo'],
    items: [
      { fields: { name: '示例', staffNo: '0008' } },
      { fields: { name: '示例乙' } },
    ],
  });
  const { app, host } = mount();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelRoster.partial'),
  );
  expect(host.querySelector('input[value=staffNo]')).toBeNull();
  app.unmount();
});

// 重新打开从服务端恢复本人申请，不从浏览器缓存读取。
it('打开抽屉回查本人最近的导出历史，按公司时区显示且过期不可下载', async () => {
  history.mockClear().mockResolvedValueOnce({
    timeZone: 'Asia/Shanghai',
    items: [
      { requestId: 'r', createdAt: '2026-12-28T16:10:00Z', state: 'EXPIRED' },
    ],
  });
  const { app, host } = mount();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('2026-12-29 00:10'),
  );
  expect(history).toHaveBeenCalledWith({ history: true });
  expect(host.textContent).toContain('personnelRoster.expired');
  expect(host.textContent).not.toContain('personnelRoster.download');
  app.unmount();
});

// 分别准备有页签的新批次和旧批次。
function expiredHistory() {
  history.mockResolvedValueOnce({
    timeZone: 'Asia/Shanghai',
    items: [
      { requestId: 'a', tab: 'EXITED', state: 'EXPIRED' },
      { requestId: 'b', state: 'EXPIRED' },
    ],
  });
  notice.mockClear();
}

// 旧批次不可猜测所属页签，重新导出必须由用户确认当前名单。
it('从过期记录重新导出前确认当前条件，历史页签按回执显示', async () => {
  expiredHistory();
  const { app, host } = mount();
  await vi.waitFor(() =>
    expect(host.querySelectorAll('tbody tr')).toHaveLength(2),
  );
  const [first, last] = host.querySelectorAll('tbody tr');
  expect(first?.textContent).toContain('personnelRoster.EXITED');
  expect(last?.querySelector('td:nth-child(2)')?.textContent?.trim()).toBe(
    'personnelRoster.title',
  );
  first?.querySelector('button')?.click();
  expect(notice).toHaveBeenCalledWith(
    expect.objectContaining({
      content: 'personnelRoster.againHelp',
      onOk: expect.any(Function),
    }),
  );
  app.unmount();
});

// 没有的时间和人数写成文字，手机上每格带着列名。
it('历史记录没有人数和到期时间时写没有记录', async () => {
  expiredHistory();
  const { app, host } = mount();
  await vi.waitFor(() =>
    expect(host.querySelectorAll('tbody tr')).toHaveLength(2),
  );
  const cells = host.querySelectorAll('tbody tr:first-child td');
  expect(cells[2]?.textContent?.trim()).toBe('os.none');
  expect(cells[4]?.textContent?.trim()).toBe('os.none');
  expect((cells[2] as HTMLElement).dataset.label).toBe('personnelRoster.count');
  expect(host.textContent).not.toContain('—');
  app.unmount();
});
