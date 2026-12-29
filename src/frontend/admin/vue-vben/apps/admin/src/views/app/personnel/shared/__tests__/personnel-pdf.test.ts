// 只用合成文件头验证浏览器预览的生命周期。
import { effectScope } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import { clearPersonnel } from '../../../../../stores/personnel';
import { photoViewer } from '../photo-viewer';

afterEach(() => vi.unstubAllGlobals());

// 模拟浏览器原生预览，不写入文件。
function setup() {
  const scope = effectScope();
  const revoke = vi.fn();
  const create = vi
    .fn()
    .mockReturnValueOnce('blob:first')
    .mockReturnValueOnce('blob:second');
  vi.stubGlobal('URL', { createObjectURL: create, revokeObjectURL: revoke });
  const shown = vi.fn();
  const read = async () => ({
    content: btoa('%PDF-1.4'),
    mediaType: 'application/pdf',
    readKey: '本次读取',
  });
  const viewer = scope.run(() => photoViewer(read, shown));
  if (!viewer) throw new Error('缺少查看组件');
  return {
    scope,
    viewer,
    shown,
    create,
    revoke,
    canvas: document.createElement('canvas'),
  };
}

it('原生预览加载后才回执一次，关闭立即释放', async () => {
  const { scope, viewer, shown, create, revoke, canvas } = setup();
  await viewer.open(canvas);
  expect(create).toHaveBeenCalledWith(
    expect.objectContaining({ type: 'application/pdf' }),
  );
  expect(shown).not.toHaveBeenCalled();
  const url = viewer.pdf.value;
  expect(url).toContain('blob:first#toolbar=0');
  await viewer.loaded(url);
  await viewer.loaded(url);
  expect(shown).toHaveBeenCalledOnce();
  expect(shown).toHaveBeenCalledWith('本次读取');
  viewer.clear();
  expect(revoke).toHaveBeenCalledWith('blob:first');
  expect(viewer.pdf.value).toBe('');
  scope.stop();
});

it('切换和失权后，迟到的加载事件不回执', async () => {
  const { scope, viewer, shown, revoke, canvas } = setup();
  await viewer.open(canvas);
  const old = viewer.pdf.value;
  await viewer.open(canvas);
  expect(revoke).toHaveBeenCalledWith('blob:first');
  await viewer.loaded(old);
  const current = viewer.pdf.value;
  clearPersonnel();
  await viewer.loaded(current);
  expect(revoke).toHaveBeenCalledWith('blob:second');
  expect(shown).not.toHaveBeenCalled();
  scope.stop();
});
