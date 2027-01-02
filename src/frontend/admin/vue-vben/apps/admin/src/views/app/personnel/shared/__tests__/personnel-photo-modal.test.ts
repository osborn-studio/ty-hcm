// 非内嵌查看只放大原画布，关闭后再打开必须重新读取。
import { createApp, nextTick } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import PersonnelPhoto from '../personnel-photo.vue';

// 模拟框架弹层的打开与关闭事件，保留真实照片读取和清场。
const modal = vi.hoisted(() => vi.fn());
vi.mock('@vben/common-ui', () => ({
  useVbenModal: (options: object) => {
    modal(options);
    return [
      { template: '<section><slot /></section>' },
      { open: vi.fn(), close: vi.fn() },
    ];
  },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('../../../../../api', async () => ({
  ...(await import('../../../../../stores/personnel')),
  personnelMessage: () => '重试',
}));

// 清理合成解码器。
afterEach(() => vi.unstubAllGlobals());

// 不使用真实照片，记录画布生命周期。
function decoder() {
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn().mockResolvedValue({ width: 42, height: 21, close: vi.fn() }),
  );
}

// 挂载实际非内嵌照片并代替画布绘制方法。
function mount() {
  decoder();
  const read = vi
    .fn()
    .mockResolvedValue({ content: 'AQID', readKey: '合成凭据' });
  const app = createApp(PersonnelPhoto, {
    read,
    shown: vi.fn(),
    label: '查看',
  });
  app.component('a-button', { template: '<button><slot /></button>' });
  const host = document.createElement('div');
  app.mount(host);
  const canvas = host.querySelector('canvas');
  if (!canvas) throw new Error('缺少画布');
  Object.assign(canvas, { getContext: () => ({ drawImage: vi.fn() }) });
  return { app, host, read, canvas };
}

// 直接通过弹层关闭也必须复位，不能只在外部调用关闭时清理。
it('详情照片支持放大缩小，关闭清空，重新打开恢复默认比例', async () => {
  const { app, host, read, canvas } = mount();
  const options = modal.mock.calls[0]?.[0];
  await options.onOpened();
  expect(host.textContent).toContain('personnel.enlarge');
  host.querySelector('section button')?.dispatchEvent(new Event('click'));
  await nextTick();
  expect(host.textContent).toContain('personnel.reduce');
  expect(canvas.classList.contains('w-[200%]')).toBe(true);
  expect(read).toHaveBeenCalledOnce();
  // 原生关闭后以新回执重新读照。
  options.onOpenChange(false);
  expect(canvas.width).toBe(0);
  await options.onOpened();
  expect(read).toHaveBeenCalledTimes(2);
  expect(canvas.classList.contains('w-[200%]')).toBe(false);
  app.unmount();
});

// 核验和到岗弹窗里的照片放大后盖满屏幕，退出键只缩小照片，不连外面的弹窗一起关。
it('内嵌照片放大后按退出键只缩小，平时不拦退出键', async () => {
  decoder();
  const draw = { drawImage: vi.fn() } as unknown as CanvasRenderingContext2D;
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(
    draw as never,
  );
  const app = createApp(PersonnelPhoto, {
    inline: true,
    label: '证件',
    read: vi.fn().mockResolvedValue({ content: 'AQID', readKey: '合成凭据' }),
    shown: vi.fn(),
  });
  app.component('a-button', { template: '<button><slot /></button>' });
  const host = document.createElement('div');
  const outside = vi.fn(); // 外面的弹窗收到的退出键
  host.addEventListener('keydown', outside);
  app.mount(host);
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnel.enlarge'),
  );
  const figure = host.querySelector('figure') as HTMLElement;
  const escape = () =>
    figure.dispatchEvent(
      new KeyboardEvent('keydown', { bubbles: true, key: 'Escape' }),
    );
  host.querySelector('button')?.dispatchEvent(new Event('click'));
  await nextTick();
  // 放大时带上返回键认得的标记。
  expect(figure.dataset.backLayer).toBe('');
  escape();
  await nextTick();
  expect(figure.dataset.backLayer).toBeUndefined();
  expect(outside).not.toHaveBeenCalled();
  escape();
  expect(outside).toHaveBeenCalledOnce();
  app.unmount();
});
