// 原件只解码到当前画布，不用图片地址、浏览器存储或查询缓存。
import { getCurrentInstance, onDeactivated, onScopeDispose, ref } from 'vue';

import { onPersonnelClear } from '../../../../stores/personnel';

export interface PhotoSource {
  read: () => Promise<{ content?: string; readKey?: string; viewKey?: string }>; // 获取授权原件
  shown: (key: string) => Promise<unknown>; // 绑定同次请求的对象、用途和版本
}

// 无法完整绘制时不得登记已展示。
async function paint(
  canvas: HTMLCanvasElement,
  content: string,
  current: () => boolean,
) {
  const bytes = Uint8Array.from(atob(content), (c) => c.charCodeAt(0));
  const bitmap = await createImageBitmap(new Blob([bytes]));
  try {
    if (!current()) return;
    const context = canvas.getContext('2d');
    if (!context) throw new Error('PER_UNAVAILABLE');
    canvas.width = bitmap.width;
    canvas.height = bitmap.height;
    context.drawImage(bitmap, 0, 0);
  } finally {
    bitmap.close();
  }
}

// 页面隐藏、失权、KeepAlive 切出或卸载时清除原件。
function cleanup(clear: () => void) {
  const hide = () => {
    if (document.hidden) clear();
  };
  onPersonnelClear(clear);
  if (getCurrentInstance()) onDeactivated(clear);
  window.addEventListener('pagehide', clear);
  document.addEventListener('visibilitychange', hide);
  onScopeDispose(() => {
    clear();
    window.removeEventListener('pagehide', clear);
    document.removeEventListener('visibilitychange', hide);
  });
}

// 闭包只保留当前画布，不保存读取正文。
export function photoViewer(
  read: PhotoSource['read'],
  shown: PhotoSource['shown'],
) {
  const visible = ref(false);
  let active: HTMLCanvasElement | undefined;
  let generation = 0;
  // 将画布宽度置零同时清除像素和绘图状态。
  function clear() {
    generation++;
    if (active) active.width = 0;
    active = undefined;
    visible.value = false;
  }
  cleanup(clear);
  // 每次打开都重新取原件。
  async function open(canvas: HTMLCanvasElement) {
    clear();
    active = canvas;
    const request = generation;
    const current = () => generation === request;
    try {
      const body = await read();
      if (!current()) return;
      const key = body.readKey ?? body.viewKey;
      if (!key || !body.content) throw new Error('PER_INVALID');
      await paint(canvas, body.content, current);
      if (!current()) return;
      visible.value = true;
      await shown(key);
    } catch (error) {
      if (!current()) return;
      clear();
      throw error;
    }
  }
  return { open, clear, visible };
}
