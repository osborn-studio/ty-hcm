// 新版入职详情：右栏的工资、资料里的证件号和卡号默认遮住，点了才取这一项。
import { createApp } from 'vue';

import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import EntryDetail from './entry-detail.vue';
import { entryReader } from './reveal';

const api = vi.hoisted(() => ({ ReadEntryVerification: vi.fn() }));
const capability = vi.hoisted(() => vi.fn());
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    { template: '<section><slot/></section>' },
    { open: vi.fn() },
  ],
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../api/composables/personnel')),
  usePersonnel: () => ({ verify: api }),
  personnelApi: { PersonnelCapabilities: capability },
  personnelMessage: () => '',
  personnelLabel: (_group: string, key: string) => key,
}));
vi.mock('#/views/app/personnel/shared', async () => {
  const masked = await import('../personnel/shared/personnel-masked.vue');
  const empty = { template: '<i/>' };
  return {
    PersonnelMasked: masked.default,
    PersonnelState: { template: '<div><slot/></div>' },
    PersonnelHistory: empty,
    PersonnelPhoto: empty,
    PersonnelTag: empty,
  };
});

const target = { caseId: '7' };
const full = '99000020000229001X'; // 虚构证件号
const page = { app: undefined as ReturnType<typeof createApp> | undefined };
beforeEach(() => {
  capability.mockReset().mockResolvedValue({ items: [{ action: 'submit' }] });
  api.ReadEntryVerification.mockReset();
});
// 卸载后恢复真实时钟。
afterEach(() => {
  page.app?.unmount();
  page.app = undefined;
  vi.useRealTimers();
});

// 打开一张虚构入职单。
async function open(detail: object) {
  api.ReadEntryVerification.mockResolvedValueOnce({ target, ...detail });
  const row = { caseId: '7', employeeName: '示例甲' };
  const app = createApp(EntryDetail, { allow: () => [], row, version: 1 });
  app.config.globalProperties.$t = (key: string) => key;
  app.component('AButton', { template: '<button><slot/></button>' });
  const host = document.createElement('div');
  app.mount(host);
  page.app = app;
  await vi.waitFor(() => expect(host.textContent).toContain('•'));
  const buttons = () => [
    ...host.querySelectorAll<HTMLButtonElement>('button[aria-label]'),
  ];
  return { buttons, host, press: () => buttons()[0]?.click() };
}

it('办理中的单子只遮住工资，点了按同一张单取', async () => {
  const arrangement = { date: '2027-01-02', unit: 'MONTH', currency: 'CNY' };
  const { host, press } = await open({ arrangement, masked: { salary: '' } });
  expect(host.textContent).toContain('••••••');
  expect(api.ReadEntryVerification).toHaveBeenCalledOnce();
  api.ReadEntryVerification.mockResolvedValueOnce({
    target,
    arrangement: { salary: '6300.00' },
  });
  press();
  await vi.waitFor(() => expect(host.textContent).toContain('6300.00'));
  expect(api.ReadEntryVerification).toHaveBeenLastCalledWith({
    caseId: '7',
    purpose: 'DETAIL',
    reveal: 'salary',
  });
});

it('取消的单子显示后四位，办理权限变化后重新遮住', async () => {
  vi.useFakeTimers({ toFake: ['clearTimeout', 'setTimeout'] });
  const masked = { 'identity.number': '001X' };
  const values = { 'identity.kind': 'CN_ID' };
  const { host, press } = await open({ masked, values });
  expect(host.textContent).toContain('•••• 001X');
  const reply = { target, values: { 'identity.number': full } };
  api.ReadEntryVerification.mockResolvedValueOnce(reply);
  press();
  await vi.advanceTimersByTimeAsync(0);
  expect(host.textContent).toContain(full);
  await vi.advanceTimersByTimeAsync(5000);
  expect(host.textContent).toContain(full);
  capability.mockResolvedValue({ items: [] });
  await vi.advanceTimersByTimeAsync(5000);
  expect(host.textContent).not.toContain(full);
  expect(host.textContent).toContain('•••• 001X');
});

it('取消的单子两个号码各点各的，没有权限的那项整项不出现', async () => {
  const masked = { 'bank.number': '5678', 'identity.number': '001X' };
  const first = await open({ masked });
  expect(first.buttons()).toHaveLength(2);
  const reply = { target, values: { 'bank.number': '000012345678' } };
  api.ReadEntryVerification.mockResolvedValueOnce(reply);
  first.buttons()[1]?.click();
  await vi.waitFor(() =>
    expect(first.host.textContent).toContain('000012345678'),
  );
  expect(api.ReadEntryVerification).toHaveBeenLastCalledWith({
    caseId: '7',
    purpose: 'DETAIL',
    reveal: 'bank.number',
  });
  // 看了卡号，证件号仍然遮着。
  expect(first.host.textContent).toContain('•••• 001X');
  page.app?.unmount();
  const next = await open({ masked: { 'bank.number': '5678' } });
  expect(next.buttons()).toHaveLength(1);
  expect(next.host.textContent).not.toContain('identity');
  expect(next.host.textContent).not.toContain('amount');
});

it('返回的不是这张单时不显示', async () => {
  const other = { target: { caseId: '8' }, arrangement: { salary: '1.00' } };
  api.ReadEntryVerification.mockResolvedValueOnce(other);
  await expect(entryReader(api, '7').read('salary')).rejects.toMatchObject({
    code: 409,
  });
});
