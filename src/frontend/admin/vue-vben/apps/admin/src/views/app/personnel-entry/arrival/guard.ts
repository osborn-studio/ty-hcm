// 办理中并发互斥，网络中断仅回查原请求。各个办理步骤分别保留请求号。
import { ref } from 'vue';

import { personnelCommand, personnelFailure, personnelMessage } from '#/api';

import { approvalConflict } from '../../personnel/approval/conflict';
import { t } from './display';

// 不将后端原文或凭据送入提示。
export function invalid(code = 400): never {
  throw Object.assign(new Error('PER_INVALID'), { code });
}

// 办理是当场完成的，超过一分钟还没结果就要告诉办理人下一步。
const STALL = 60_000;
type Lookup = () => Promise<unknown>;
type Watch = ReturnType<typeof createState>;

// 本次窗口持有的回查入口，失效后不存储到浏览器。
function createState() {
  return {
    busy: ref(false), // 连点锁
    error: ref(''), // 安全提示
    conflict: ref(false), // 等待重读
    pending: ref(false), // 结果未明
    stalled: ref(false), // 未明已久，提示下一步并允许离开
    timer: undefined as ReturnType<typeof setTimeout> | undefined, // 未明计时
    lookup: undefined as Lookup | undefined, // 单步回查
  };
}

// 从第一次未明开始计时，再次查询不重新计，查清后收起提示。
function hold(state: Watch, pending: boolean) {
  if (pending === state.pending.value) return;
  state.pending.value = pending;
  state.stalled.value = false;
  clearTimeout(state.timer);
  if (pending)
    state.timer = setTimeout(() => (state.stalled.value = true), STALL);
}

// 查询失败不能把未查清的状态切回可提交。
async function run(state: Watch, task: Lookup, query = false) {
  const blocked = state.pending.value || state.conflict.value;
  if (state.busy.value || (!query && blocked)) return;
  state.busy.value = true;
  state.error.value = '';
  try {
    await task();
  } catch (error) {
    const kind = personnelFailure(error);
    hold(
      state,
      !!state.lookup && (query || kind === 503 || kind === 'network'),
    );
    state.conflict.value = !state.pending.value && kind === 409;
    // 同名未核优先说明前置条件，仍清空旧查验并要求重读。
    state.error.value = state.conflict.value
      ? (approvalConflict(error) ?? t('changed'))
      : personnelMessage(error);
    if (!state.pending.value) state.lookup = undefined;
  } finally {
    state.busy.value = false;
  }
}

// 查询只取该步结果，绝不隐式启动下一步写入。
function track<T extends object, R>(
  state: Watch,
  send: (input: { requestId: string } & T) => Promise<R>,
  read: (id: string) => Promise<R | undefined>,
) {
  const once = personnelCommand<T, R>(send, async (id) => {
    const value = await read(id);
    return value === undefined ? { done: false } : { done: true, value };
  });
  // 原请求号由公用命令保存。
  return async (input: T) => {
    state.lookup = () => once(input);
    const result = await once(input);
    state.lookup = undefined;
    return result;
  };
}

// 回查和重读不执行原操作。
async function lookup(state: Watch) {
  await state.lookup?.();
  state.lookup = undefined;
  hold(state, false);
}

// 回读最新版本后再放行。
async function reload(state: Watch, load: Lookup) {
  if (state.pending.value) return;
  await load();
  state.conflict.value = false;
}

// 查询发生冲突时保留草稿，用户主动读取后才能解锁。
export function operationGuard() {
  const state = createState();
  return {
    ...state,
    command: <T extends object, R>(
      send: (input: { requestId: string } & T) => Promise<R>,
      read: (id: string) => Promise<R | undefined>,
    ) => track(state, send, read),
    run: (task: Lookup) => run(state, task),
    query: () => run(state, () => lookup(state), true),
    reload: (load: Lookup) => run(state, () => reload(state, load), true),
  };
}
