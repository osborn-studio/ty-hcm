// 图片只解码到画布，PDF 仅在本次预览期间持有临时地址。
import {
  getCurrentInstance,
  nextTick,
  onDeactivated,
  onScopeDispose,
  ref,
} from 'vue';

import { onPersonnelClear } from '../../../../stores/personnel';

export interface PhotoSource {
  read: () => Promise<{
    content?: string;
    mediaType?: string;
    readKey?: string;
    viewKey?: string;
  }>; // 获取授权原件
  shown: (key: string) => Promise<unknown>; // 绑定同次请求的对象、用途和版本
}

// 无法完整绘制时不得登记已展示。
async function paint(
  canvas: HTMLCanvasElement,
  content: string,
  current: () => boolean,
) {
  const bytes = Uint8Array.from(atob(content), (c) => c.codePointAt(0) ?? 0);
  const bitmap = await createImageBitmap(new Blob([bytes]));
  try {
    // 异步解码期间若已关闭，不再绘制。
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
  // 同时覆盖切换浏览器标签和离开当前文档。
  window.addEventListener('pagehide', clear);
  document.addEventListener('visibilitychange', hide);
  onScopeDispose(() => {
    clear();
    window.removeEventListener('pagehide', clear);
    document.removeEventListener('visibilitychange', hide);
  });
}

// 控制器仅保留当前画布，不保存读取正文。
class Viewer {
  readonly pdf = ref(''); // 内存中当前文档的预览地址
  private pending = ''; // 等待原生加载完成的回执
  private active?: HTMLCanvasElement; // 本次显示的画布
  private generation = 0; // 单次查看代次
  readonly visible = ref(false); // 当前画布有内容

  // 同次读取与回执使用一致的用途和材料版本。
  constructor(private source: PhotoSource) {
    cleanup(() => this.clear());
  }

  // 完整绘制并显示后再登记已看过。
  private async display(canvas: HTMLCanvasElement, current: () => boolean) {
    const body = await this.source.read();
    if (!current()) return;
    const key = body.readKey ?? body.viewKey;
    if (!key || !body.content) throw new Error('PER_INVALID');
    if (
      body.mediaType === 'application/pdf' ||
      body.content.startsWith('JVBERi0')
    ) {
      this.previewDocument(body.content, key);
      return;
    }
    await paint(canvas, body.content, current);
    if (!current()) return;
    this.visible.value = true;
    await nextTick();
    if (current()) await this.source.shown(key);
  }

  // 浏览器负责显示 PDF，隐藏工具条，不暴露原件下载入口。
  private previewDocument(content: string, key: string) {
    const bytes = Uint8Array.from(atob(content), (c) => c.codePointAt(0) ?? 0);
    if (!atob(content.slice(0, 8)).startsWith('%PDF-'))
      throw new Error('PER_INVALID');
    const file = new Blob([bytes], { type: 'application/pdf' });
    this.pending = key;
    this.pdf.value = URL.createObjectURL(file) + '#toolbar=0&navpanes=0';
  }

  // 只接受本次文档的首次加载完成事件。
  async loaded(url: string) {
    if (!this.pending || url !== this.pdf.value) return;
    const key = this.pending;
    this.pending = '';
    this.visible.value = true;
    try {
      await this.source.shown(key);
    } catch (error) {
      if (url !== this.pdf.value) return;
      this.clear();
      throw error;
    }
  }

  // 将画布宽度置零同时清除像素和绘图状态。
  clear() {
    this.generation++;
    if (this.pdf.value) URL.revokeObjectURL(this.pdf.value.split('#')[0] ?? '');
    this.pdf.value = '';
    this.pending = '';
    if (this.active) this.active.width = 0;
    this.active = undefined;
    this.visible.value = false;
  }

  // 每次打开都重新取原件，旧回执失败不能影响新的查看。
  async open(canvas: HTMLCanvasElement) {
    this.clear();
    this.active = canvas;
    const request = this.generation;
    const current = () => this.generation === request;
    try {
      await this.display(canvas, current);
    } catch (error) {
      // 迟到的错误不影响当前原件。
      if (!current()) return;
      this.clear();
      throw error;
    }
  }
}

// 绑定生命周期并保留原有读照、回执调用方式。
export function photoViewer(
  read: PhotoSource['read'],
  shown: PhotoSource['shown'],
) {
  return new Viewer({ read, shown });
}
