// 合成解码器只返回尺寸，不生成真实照片或访问外部网络。
import { effectScope } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import { clearPersonnel } from '../../../../../stores/personnel';
import { photoViewer } from '../photo-viewer';

// 每项测试后还原解码器。
afterEach(() => {
  vi.unstubAllGlobals();
});

// 画布使用替身记录绘制顺序。
function setup() {
  const scope = effectScope();
  const drawImage = vi.fn();
  const close = vi.fn();
  const canvas = Object.assign(document.createElement('canvas'), {
    getContext: () => ({ drawImage }),
  });
  // 解码结果可追踪何时释放。
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn().mockResolvedValue({ width: 60, height: 30, close }),
  );
  const read = vi.fn().mockResolvedValue({ content: 'AQID', readKey: '凭据' });
  const shown = vi.fn();
  const viewer = scope.run(() => photoViewer(read, shown));
  if (!viewer) throw new Error('缺少查看组件');
  return { scope, drawImage, close, canvas, read, shown, viewer };
}

// 只在完整绘制后回传本次凭据，并立即释放解码对象。
it('关闭、切换标签和撤权都清空画布，重新查看必须重新读', async () => {
  const { scope, drawImage, canvas, read, shown, viewer, close } = setup();
  await viewer.open(canvas);
  const [order] = shown.mock.invocationCallOrder;
  if (!order) throw new Error('缺少展示回执');
  expect(drawImage.mock.invocationCallOrder[0]).toBeLessThan(order);
  expect(shown).toHaveBeenCalledWith('凭据');
  expect(close).toHaveBeenCalledOnce();
  // 依次模拟关闭、切走和授权收回。
  viewer.clear();
  expect(canvas.width).toBe(0);
  await viewer.open(canvas);
  window.dispatchEvent(new Event('pagehide'));
  expect(canvas.width).toBe(0);
  await viewer.open(canvas);
  clearPersonnel();
  expect(canvas.width).toBe(0);
  expect(read).toHaveBeenCalledTimes(3);
  scope.stop();
});

// 过期传输不可绘制和回执。
it('读到前关闭或失权不产生已看过的回执', async () => {
  const { scope, canvas, viewer, shown, drawImage } = setup();
  const old = viewer.open(canvas);
  viewer.clear();
  await old;
  expect(shown).not.toHaveBeenCalled();
  expect(drawImage).not.toHaveBeenCalled();
  scope.stop();
});

// 回执失败不留内容；工资卡沿用不同的查阅键。
it('核卡失败回收画布且不吞错', async () => {
  const { scope, canvas, viewer, shown, read } = setup();
  read.mockResolvedValueOnce({ content: 'AQID', viewKey: '核卡' });
  shown.mockRejectedValueOnce({ code: 403 });
  await expect(viewer.open(canvas)).rejects.toMatchObject({ code: 403 });
  expect(shown).toHaveBeenCalledWith('核卡');
  expect(canvas.width).toBe(0);
  scope.stop();
});
