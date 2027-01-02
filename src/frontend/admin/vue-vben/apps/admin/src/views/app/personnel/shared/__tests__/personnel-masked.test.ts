// 默认只有遮住的样子，点「查看」才取完整内容，离开、换人或失权马上清掉。
import { createApp, h, nextTick, reactive } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import zh from '../../../../../locales/langs/zh-CN/personnel.json';
import { clearPersonnel } from '../../../../../stores/personnel';
import PersonnelMasked from '../personnel-masked.vue';

// 文案直接取中文包，缺词时测试会失败。
vi.mock('@vben/locales', () => ({
  $t: (key: string) => Reflect.get(zh, key.slice(10)),
}));
vi.mock('../../../../../api', async () => ({
  ...(await import('../../../../../stores/personnel')),
  ...(await import('../../../../../api/composables/personnel')),
}));

const full = '99000020000229001X'; // 虚构证件号
const page = { app: undefined as ReturnType<typeof createApp> | undefined };

// 每项测试后卸载，恢复真实时钟。
afterEach(() => {
  page.app?.unmount();
  page.app = undefined;
  vi.useRealTimers();
  vi.restoreAllMocks();
});

// 父组件可换人，模拟页面切换公司或员工。
function mount(extra: object = {}) {
  const read = vi.fn(async () => full);
  const props = reactive({
    label: '证件号码',
    subject: 'a',
    tail: '001X',
    read,
    ...extra,
  });
  const app = createApp({ render: () => h(PersonnelMasked, { ...props }) });
  app.component('a-button', { template: '<button><slot /></button>' });
  const host = document.createElement('div');
  app.mount(host);
  page.app = app;
  const press = async () => {
    host.querySelector<HTMLButtonElement>('button')?.click();
    await vi.waitFor(() => expect(props.read).toHaveBeenCalled());
    await nextTick();
    await nextTick();
  };
  return { host, press, props };
}

it('打开时只有后四位且不发请求，点了才显示，再点重新遮住', async () => {
  const { host, press, props } = mount();
  expect(host.textContent).toContain('•••• 001X');
  expect(host.textContent).toContain('查看');
  expect(props.read).not.toHaveBeenCalled();
  await press();
  expect(host.textContent).toContain(full);
  host.querySelector<HTMLButtonElement>('button')?.click();
  await nextTick();
  expect(host.textContent).not.toContain(full);
  expect(props.read).toHaveBeenCalledOnce();
});

it('没有后四位时全部遮住，单位照旧显示，金额按约定格式显示', async () => {
  const { host, press } = mount({
    tail: '',
    read: vi.fn(async () => '6300.00'),
    format: (value: string) => `¥${value}`,
  });
  expect(host.textContent).toContain('••••••');
  expect(host.textContent).not.toMatch(/\d/);
  await press();
  expect(host.textContent).toContain('¥6300.00');
});

it('不能查看的地方只显示遮住的样子，没有按钮', () => {
  const { host } = mount({ read: undefined });
  expect(host.textContent).toContain('•••• 001X');
  expect(host.querySelector('button')).toBeNull();
});

// 每一种离开都必须清掉，不能只靠卸载。
it.each([
  ['换人', (props: { subject: string }) => (props.subject = 'b')],
  ['退出登录或切换账套', () => clearPersonnel()],
  ['离开页面', () => window.dispatchEvent(new Event('pagehide'))],
])('%s马上重新遮住', async (_name, leave) => {
  const { host, press, props } = mount();
  await press();
  expect(host.textContent).toContain(full);
  leave(props);
  await nextTick();
  expect(host.textContent).not.toContain(full);
  expect(host.textContent).toContain('•••• 001X');
});

it('切到别的浏览器标签页也重新遮住', async () => {
  const { host, press } = mount();
  await press();
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
  document.dispatchEvent(new Event('visibilitychange'));
  await nextTick();
  expect(host.textContent).not.toContain(full);
});

// 人走开忘了关时也不会一直露着，再点要重新取一次并重新留记录。
it('显示满一分钟自动重新遮住，再看要重新取', async () => {
  vi.useFakeTimers();
  const { host, props } = mount();
  const press = () => host.querySelector<HTMLButtonElement>('button')?.click();
  press();
  await vi.advanceTimersByTimeAsync(59_000);
  expect(host.textContent).toContain(full);
  await vi.advanceTimersByTimeAsync(1000);
  expect(host.textContent).not.toContain(full);
  expect(host.textContent).toContain('•••• 001X');
  press();
  await vi.advanceTimersByTimeAsync(0);
  expect(host.textContent).toContain(full);
  expect(props.read).toHaveBeenCalledTimes(2);
  // 每次都从头计时，前一次的计时不会提前遮住这一次。
  await vi.advanceTimersByTimeAsync(59_000);
  expect(host.textContent).toContain(full);
});

it('换人后才返回的内容不显示', async () => {
  let finish = (_value: string) => {};
  const read = vi.fn(() => new Promise<string>((done) => (finish = done)));
  const { host, press, props } = mount({ read });
  await press();
  props.subject = 'b';
  finish(full);
  await nextTick();
  await nextTick();
  expect(host.textContent).not.toContain(full);
});

it.each([
  [{ code: 500 }, zh.revealFailed],
  [{ code: 409 }, zh.revealChanged],
  [new TypeError('断网'), zh.revealNetwork],
])('没有取到时说明原因，不显示内容 %#', async (error, message) => {
  const { host, press } = mount({ read: vi.fn().mockRejectedValue(error) });
  await press();
  await vi.waitFor(() => expect(host.textContent).toContain(message));
  expect(host.textContent).toContain('•••• 001X');
  expect(host.textContent).toContain('查看');
});

it('空内容不当作成功', async () => {
  const { host, press } = mount({ read: vi.fn(async () => '') });
  await press();
  await vi.waitFor(() => expect(host.textContent).toContain(zh.revealFailed));
});

// 只在显示期间核对权限版本，遮住后不再请求。
it.each([
  ['版本变了', async () => 'v2'],
  [
    '权限被收回',
    async () => {
      throw Object.assign(new Error('PER_FORBIDDEN'), { code: 403 });
    },
  ],
])('显示期间%s，马上重新遮住', async (_name, changed) => {
  vi.useFakeTimers();
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  const check = vi.fn(async () => 'v1');
  const { host } = mount({ guard: { version: 'v1', check } });
  await vi.advanceTimersByTimeAsync(20_000);
  expect(check).not.toHaveBeenCalled();
  host.querySelector<HTMLButtonElement>('button')?.click();
  await vi.advanceTimersByTimeAsync(5000);
  expect(host.textContent).toContain(full);
  check.mockImplementation(changed);
  await vi.advanceTimersByTimeAsync(5000);
  expect(host.textContent).not.toContain(full);
  const sent = check.mock.calls.length;
  await vi.advanceTimersByTimeAsync(20_000);
  expect(check).toHaveBeenCalledTimes(sent);
});

// 完整内容只在当前组件里，浏览器存储、地址和控制台都不能留下。
it('查看后不写进浏览器存储、地址和控制台，离开后页面里也没有', async () => {
  const logs = (['log', 'info', 'warn', 'error', 'debug'] as const).map((key) =>
    vi.spyOn(console, key).mockImplementation(() => {}),
  );
  const { host, press } = mount();
  await press();
  expect(host.textContent).toContain(full);
  const kept = [{ ...localStorage }, { ...sessionStorage }, document.cookie];
  const said = logs.flatMap((log) => log.mock.calls);
  expect(JSON.stringify([kept, location.href, said])).not.toContain(full);
  // 属性里也不带原文，读屏名称只说明是哪一项。
  expect(host.innerHTML.split(full)).toHaveLength(2);
  clearPersonnel();
  await nextTick();
  expect(host.innerHTML).not.toContain(full);
});

// 取不到时只说怎么办，接口原文可能带着号码，不能照搬到页面。
it('失败提示不带接口返回的原文', async () => {
  const error = Object.assign(new Error(full), { code: 500, message: full });
  const { host, press } = mount({ read: vi.fn().mockRejectedValue(error) });
  await press();
  await vi.waitFor(() =>
    expect(host.querySelector('[role=alert]')).not.toBeNull(),
  );
  expect(host.innerHTML).not.toContain(full);
});
