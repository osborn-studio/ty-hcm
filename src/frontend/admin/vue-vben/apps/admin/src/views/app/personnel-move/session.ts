// 单据事务沿用人事请求号，在结果不明和版本冲突时只允许读。
import type { Row } from './list';
import type { Checks } from './rules';

import { ref } from 'vue';

import { personnelCommand, personnelFailure } from '#/api';

import zh from '../../../locales/langs/zh-CN/personnelMove.json';
import { problems } from './rules';

// 写入时捕获原始请求，回查不能使用表单后续变动的内容。
type Original<T> = { requestId: string } & T;
type Resolve<T, R> = (input: Original<T>) => Promise<R | undefined>;

// 未查清前保留原稿和查询标识，不用审批列表的消失推断成功。
export function operation<T extends object, R>(
  write: (value: Original<T>) => Promise<R>,
  read: (id: string) => Promise<unknown>,
  resolve?: Resolve<T, R>,
) {
  const unknown = ref(false);
  const conflict = ref(false);
  const { send, current } = trackedCommand(write, resolve);
  const query = recovery(unknown, () => send(current()));
  const run = runner({ unknown, conflict }, send, () =>
    read(current().requestId),
  );
  return { run, query, unknown, conflict };
}

// 写入与查证共用同一个命令实例，由其管理请求号与只读状态。
function trackedCommand<T extends object, R>(
  write: (value: Original<T>) => Promise<R>,
  resolve?: Resolve<T, R>,
) {
  let original: Original<T>;
  const send = personnelCommand<T, R>(
    (input) => {
      original = input;
      return write(input);
    },
    async () => {
      const value = await resolve?.(original);
      return value ? { done: true, value } : { done: false };
    },
  );
  return { send, current: () => original };
}

// 仅在命令工具已切到只读回查时取回执，空结果和失败均继续锁住。
function recovery<R>(unknown: { value: boolean }, read: () => Promise<R>) {
  return async () => {
    if (!unknown.value) return;
    const result = await read();
    unknown.value = false;
    return result;
  };
}

// 已知业务失败可重试，待核和冲突只能查询。
function runner<T, R>(
  state: { conflict: { value: boolean }; unknown: { value: boolean } },
  send: (data: T) => Promise<R>,
  read: () => Promise<unknown>,
) {
  return async (value: T) => {
    if (state.unknown.value || state.conflict.value) {
      await read();
      return;
    }
    try {
      return await send(value);
    } catch (error) {
      const code = personnelFailure(error);
      state.unknown.value = code === 'network' || code === 503;
      state.conflict.value = code === 409;
      throw error;
    }
  };
}

// 缺少对照或最新动作不能继续送审。
export function submission(row: Row, detail?: { actions?: string[] } & Checks) {
  if (!detail || problems(detail).blocked) return false;
  return Boolean(
    row.actions?.includes('SUBMIT') &&
      (!detail.actions || detail.actions.includes('SUBMIT')),
  );
}

// 锁期仍允许待生效原单双签取消，受阻后的处置不得从这里发起。
export function confirmation(row: Row, action: string, detail?: Checks) {
  if (!detail || !row.actions?.includes(action)) return false;
  if (detail.lockCheck === '锁定期冲突')
    return action === 'CONFIRM_CANCEL' && row.progress === zh.ready;
  if (action === 'APPLY') return !problems(detail).blocked;
  return action === 'CONFIRM_CANCEL';
}

// 锁定的单据可以从核对窗口转请核查，不能自行更改生效日。
export function verification(row: Row, detail?: Checks) {
  if (detail?.lockCheck !== '锁定期冲突') return;
  return row.actions?.find((item) => item === 'BLOCK');
}
