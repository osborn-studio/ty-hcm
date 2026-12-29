// 旧组织申请与工作台继续使用原分页，新增筛选只在显式传入时发送。
import { expect, it, vi } from 'vitest';

import { workflow } from '../enterprise-workflow';

// 真实生成层序列化时，未传筛选不进入查询串。
const read = vi.hoisted(() => vi.fn());
vi.mock('../../client', () => ({
  hcmApiClient: { enterpriseWorkflow: { WorkflowDesk: read } },
}));

// 校验缺失字段补齐为 undefined，禁止更改分页或快照。
it('兼容四字段工作台请求，保留新增筛选', async () => {
  const old = { tab: 'mine', page: 1, pageSize: 10, snapshot: undefined };
  await workflow.WorkflowDesk(old);
  expect(read.mock.calls.at(-1)?.[0]).toStrictEqual({
    ...old,
    keyword: undefined,
    matter: undefined,
    storeId: undefined,
    from: undefined,
    to: undefined,
  });
  await checkFilters(old);
});

// 新增条件只在有值时传入。
async function checkFilters(old: Parameters<typeof workflow.WorkflowDesk>[0]) {
  await workflow.WorkflowDesk({
    ...old,
    keyword: '0007',
    storeId: '9223372036854775807',
  });
  expect(read.mock.calls.at(-1)?.[0]).toMatchObject({
    keyword: '0007',
    storeId: '9223372036854775807',
  });
}
