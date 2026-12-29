// 拖入文件后先选择本次获准的材料，复用同一套文件头校验与分块协议。
import type { MaterialPart } from '#/api';

import { computed, ref, shallowRef } from 'vue';

import { materialUpload, personnelMessage } from '#/api';

type Send = (category: string, part: MaterialPart) => Promise<unknown>;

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
    if (state.task.value !== task) return;
    state.busy.value = false;
    state.failure.value = personnelMessage(error);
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
  function upload(category: string) {
    if (state.busy.value || !state.file.value || !allowed().includes(category))
      return;
    if (!state.task.value || last !== category) {
      state.task.value?.cancel();
      last = category;
      state.task.value = transfer(state, send, category);
    }
    return resume(state);
  }
  const { selected, busy, percent, failure, clear } = state;
  return { selected, busy, percent, failure, clear, select, upload };
}
