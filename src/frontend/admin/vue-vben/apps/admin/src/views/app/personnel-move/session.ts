// 单据事务沿用人事请求号，在结果不明和版本冲突时只允许读。
import type { Row } from './list';
import type { Checks } from './rules';

import { ref } from 'vue';

import { personnelCommand, personnelFailure } from '#/api';

import { problems } from './rules';

// 未查清前保留原稿和查询标识，不用审批列表的消失推断成功。
export function operation<T extends object, R>(
  write: (value: T & { requestId: string }) => Promise<R>,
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
  // 已知业务失败可以重试，未知结果禁止再办。
  async function run(value: T) {
    if (unknown.value || conflict.value) {
      await read(id);
      return;
    }
    try {
      return await send(value);
    } catch (error) {
      const code = personnelFailure(error);
      unknown.value = code === 'network' || code === 503;
      conflict.value = code === 409;
      throw error;
    }
  }
  return { run, unknown, conflict };
}

// 缺少对照或最新动作不能继续送审。
export function submission(row: Row, detail?: Checks & { actions?: string[] }) {
  if (!detail || problems(detail).blocked) return false;
  return Boolean(
    row.actions?.includes('SUBMIT') &&
      (!detail.actions || detail.actions.includes('SUBMIT')),
  );
}
