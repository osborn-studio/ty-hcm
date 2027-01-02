// 拖入文件后先选择本次获准的材料，复用同一套文件头校验与分块协议。
import type { MaterialPart } from '#/api';

import { computed, ref, shallowRef } from 'vue';

import {
  materialUpload,
  personnelFailure,
  personnelMessage,
  slowNetwork,
} from '#/api';

import { readyPhoto, UnreadablePhoto } from './photo-file';
import { text } from './words';

type Send = (category: string, part: MaterialPart) => Promise<unknown>;

// 这几种失败要说清原因和下一步，其余沿用公共提示。
const reasons: Record<string, string> = {
  400: 'wrongFile',
  403: 'uploadChanged',
  404: 'uploadChanged',
  413: 'largeFile',
  503: 'uploadBroken',
  network: 'uploadBroken',
};

// 提示不含文件名。
function explain(error: unknown) {
  if (error instanceof UnreadablePhoto) return text('appleFile');
  if (slowNetwork(error)) return text('uploadSlow');
  const reason = reasons[personnelFailure(error)];
  return reason ? text(reason) : personnelMessage(error);
}

// 文件本身不合适时重试没有用，要换一份。
function unfit(error: unknown) {
  if (error instanceof UnreadablePhoto) return true;
  return [400, 413].includes(Number(personnelFailure(error)));
}

// 文件只保存在本次拖放的内存中。
function selection() {
  const file = shallowRef<File>(); // 不导出文件对象
  const selected = computed(() => Boolean(file.value));
  const busy = ref(false); // 当前传输
  const percent = ref(0); // 已有回执的进度
  const failure = ref(''); // 不含原始文件信息
  const task = shallowRef<ReturnType<typeof materialUpload>>(); // 可恢复任务
  // 切出页面或主动取消时释放内存。
  function clear() {
    task.value?.cancel();
    task.value = undefined;
    file.value = undefined;
    busy.value = false;
    percent.value = 0;
    failure.value = '';
  }
  return { file, selected, busy, percent, failure, task, clear };
}

type Drop = ReturnType<typeof selection>;

// 每个分块收到回执后才推进进度，归单前最多显示百分之九十九。
function transfer(state: Drop, send: Send, category: string) {
  const file = state.file.value;
  if (!file) throw new DOMException('已取消上传', 'AbortError');
  return materialUpload(file, async (part) => {
    const result = await send(category, part);
    if (file === state.file.value && part.ordinal) {
      const bytes = part.ordinal * 40 * 1024;
      state.percent.value = Math.min(
        99,
        Math.floor((bytes * 100) / Number(part.size)),
      );
    }
    return result;
  });
}

// 文件不合适就放掉，断网或网络太慢时留着等重试。
function fail(state: Drop, error: unknown) {
  if (unfit(error)) state.clear();
  state.busy.value = false;
  state.failure.value = explain(error);
}

// 先整理手机给的文件，再建传输。整理时换了一份或取消了，就不往下走。
async function prepare(state: Drop, send: Send, category: string) {
  const file = state.file.value;
  if (!file) return false;
  state.busy.value = true;
  try {
    const ready = await readyPhoto(file);
    if (state.file.value !== file) return false;
    state.file.value = ready;
    state.task.value = transfer(state, send, category);
    return true;
  } catch (error) {
    if (state.file.value === file) fail(state, error);
    return false;
  }
}

// 同类中断后可沿用原任务续传，不能用另一类别继续上次传输。
async function resume(state: Drop) {
  const task = state.task.value;
  if (!task) return;
  state.busy.value = true;
  try {
    const receipt = await task.resume();
    if (state.task.value !== task) return;
    state.clear();
    return receipt;
  } catch (error) {
    if (state.task.value === task) fail(state, error);
  }
}

// 当前材料范围变化后不可沿用旧类别。
export function useEntryDrop(send: Send, allowed: () => string[]) {
  const state = selection();
  let last = ''; // 上次实际发送的类别
  function select(file?: File) {
    state.clear();
    state.file.value = file;
  }
  // 不能从拖入文件名推断材料类别。
  async function upload(category: string) {
    if (state.busy.value || !state.file.value || !allowed().includes(category))
      return;
    if (!state.task.value || last !== category) {
      state.task.value?.cancel();
      last = category;
      if (!(await prepare(state, send, category))) return;
    }
    return resume(state);
  }
  // 单据换了新版本，原来传了一半的不能接着传，下次从头传同一份文件。
  function renew() {
    if (!state.busy.value) last = '';
  }
  const { selected, busy, percent, failure, clear } = state;
  return { selected, busy, percent, failure, clear, renew, select, upload };
}
