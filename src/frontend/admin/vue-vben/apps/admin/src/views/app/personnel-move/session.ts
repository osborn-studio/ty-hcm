// 单据事务沿用人事请求号，在结果不明和版本冲突时只允许读。
import type { Row } from './list';
import type { Checks } from './rules';

import { ref } from 'vue';

import { personnelCommand, personnelFailure } from '#/api';

import { problems } from './rules';

// 未查清前保留原稿和查询标识，不用审批列表的消失推断成功。
export function operation<T extends object, R>(
  write: (value: { requestId: string } & T) => Promise<R>,
  read: (id: string) => Promise<unknown>,
) {
  const unknown = ref(false);
  const conflict = ref(false);
  let id = '';
  const send = personnelCommand<T, R>(
    (input) => {
      id = input.requestId;
      return write(input);
    },
    async () => ({ done: false }),
  );
  const run = runner({ unknown, conflict }, send, () => read(id));
  return { run, unknown, conflict };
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

// 生效需全部检查通过，取消只检查锁定日期，不要求重新占用编制。
export function confirmation(row: Row, action: string, detail?: Checks) {
  if (!detail || detail.lockCheck === '锁定期冲突') return false;
  if (!row.actions?.includes(action)) return false;
  if (action === 'APPLY') return !problems(detail).blocked;
  return action === 'CONFIRM_CANCEL';
}

// 锁定的单据可以从核对窗口转请核查，不能自行更改生效日。
export function verification(row: Row, detail?: Checks) {
  if (detail?.lockCheck !== '锁定期冲突') return;
  return row.actions?.find((item) => item === 'BLOCK' || item === 'RECHECK');
}
