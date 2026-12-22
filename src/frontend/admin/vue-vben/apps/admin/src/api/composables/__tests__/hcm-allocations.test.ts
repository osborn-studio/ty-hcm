// 验证成员分配客户端的协议白名单、返回类型和无重试语义。
import { beforeEach, expect, it, vi } from 'vitest';

import {
  type HcmAllocationConfirm,
  type HcmAllocationImpact,
  type HcmAllocationInput,
  type HcmAllocationQuery,
  type HcmAllocationReceipt,
  type HcmAllocationView,
  type HcmPersonalScope,
  type HcmPersonalScopes,
  type HcmScopeChoice,
  type HcmScopeItem,
  type HcmScopeObject,
  useHcmAllocations,
} from '#/api';

// TestMutationOptions 记录 Vue Query 的实际构造参数。
type TestMutationOptions = {
  gcTime?: number;
  mutationFn: (input?: unknown) => unknown;
  retry?: boolean;
};

const request = vi.hoisted(() => vi.fn());
const useMutationMock = vi.hoisted(() =>
  vi.fn<(options: TestMutationOptions) => void>(),
);

vi.mock('@tanstack/vue-query', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/vue-query')>();
  return {
    ...actual,
    // 直接暴露真实 mutationFn，避免测试依赖组件挂载。
    useMutation: (options: TestMutationOptions) => {
      useMutationMock(options);
      return { mutateAsync: options.mutationFn };
    },
  };
});
vi.mock('../../../transport/rest', () => ({ requestApi: request }));

// 读取输入夹带企业、账套和分页字段，仅 roleId、userId 属于协议。
const allocationReadInput = {
  bookId: '8',
  page: 3,
  roleId: 7,
  tenantId: 99,
  userId: 12,
} as HcmAllocationQuery;

// 嵌套选择夹带完整对象和伪造状态，用于验证 Choice 四字段白名单。
const withExtraFields = {
  action: 'ASSIGN',
  bookId: '8',
  choices: [
    {
      dateFrom: '2026-12-18',
      dateTo: '2026-12-31',
      id: 'forged-choice',
      itemId: 'schedule.view',
      limit: ['forged-limit'],
      objectIds: [],
      objects: [{ id: 'forged-object' }],
      selected: ['forged-selected'],
    },
  ],
  from: '2026-12-18T08:00:00+08:00',
  guardVersion: '9007199254740993',
  reason: '合成成员调店',
  requestKey: 'allocation-request-1',
  roleId: 7,
  sourceVersion: 'catalog-v3',
  tenantId: 99,
  until: '2027-01-01T00:00:00+08:00',
  userId: 12,
};
const allocationPreviewInput: HcmAllocationInput = withExtraFields;

// 确认输入模拟完整编辑对象，只能回传五个冻结字段。
const allocationConfirmInput = {
  action: 'REVOKE',
  choices: allocationPreviewInput.choices,
  from: allocationPreviewInput.from,
  guardVersion: 'forged-guard',
  reason: '不得重复提交预览内容',
  requestKey: 'allocation-request-1',
  roleId: 7,
  sourceVersion: 'forged-source',
  tenantId: 99,
  ticket: 'allocation-ticket-1',
  until: allocationPreviewInput.until,
  userId: 12,
} as HcmAllocationConfirm;

// 读取响应覆盖字符串版本、嵌套对象和空选择列表。
const allocationView: HcmAllocationView = {
  context: undefined,
  assigned: true,
  from: '2026-12-18T00:00:00Z',
  guardVersion: '9007199254740993',
  items: [
    {
      id: 'schedule.view',
      limit: [],
      name: '查询排班',
      dateFrom: '',
      dateTo: '',
      until: '2027-01-01T00:00:00+08:00',
      usable: true,
      objects: [
        {
          group: '',
          id: 'store-east',
          key: 'store-1',
          kind: 'STORE',
          name: '东店',
        } as HcmScopeObject,
      ],
      selected: [],
    } as HcmScopeItem,
  ],
  roleId: 7,
  roleName: '店长',
  sourceVersion: 'catalog-v3',
  until: '2026-12-31T16:00:00Z',
  userId: 12,
};

// 预览响应保留大整数字符串版本和空差异列表。
const allocationImpact: HcmAllocationImpact = {
  review: undefined,
  from: '',
  roleName: '店长',
  until: '2027-01-01T00:00:00+08:00',
  after: [],
  before: [],
  guardVersion: '9007199254740993',
  members: '1',
  rules: '0',
  tasks: '0',
  ticket: 'allocation-ticket-1',
};

// 本人范围响应保留字符串角色标识和总数。
const personalScopes: HcmPersonalScopes = {
  context: undefined,
  items: [
    {
      group: '',
      itemId: 'schedule.view',
      itemName: '查询排班',
      key: 'store-1',
      kind: 'STORE',
      objectId: 'store-east',
      objectName: '东店',
      roleId: '9007199254740995',
      roleName: '店长',
      until: '2026-12-31T16:00:00Z',
    } as HcmPersonalScope,
  ],
  total: '9007199254740997',
};

beforeEach(() => {
  request.mockReset();
  useMutationMock.mockClear();
});

/** 核对生成客户端经统一请求层发送的路径、方法和正文。 */
function expectRequest(body: null | string, method: string, path: string) {
  expect(request).toHaveBeenCalledWith({ body, method, path });
}

/** 生成预览正文只包含十个协议字段及 Choice 四字段。 */
function previewBody(choices: HcmScopeChoice[]) {
  return JSON.stringify({
    action: 'ASSIGN',
    choices,
    from: '2026-12-18T08:00:00+08:00',
    guardVersion: '9007199254740993',
    reason: '合成成员调店',
    requestKey: 'allocation-request-1',
    roleId: 7,
    sourceVersion: 'catalog-v3',
    until: '2027-01-01T00:00:00+08:00',
    userId: 12,
  });
}

// 读取只提交角色和可选账号，返回对象不做数值或字段转换。
it('读取使用生成路由、两字段白名单并原样返回字符串和空列表', async () => {
  request.mockResolvedValue(allocationView);
  const allocations = useHcmAllocations();
  const result = await allocations.read.mutateAsync(allocationReadInput);
  expectRequest(null, 'GET', '/admin/v1/hcm/allocations?roleId=7&userId=12');
  expect(result).toBe(allocationView);
  expect(result.guardVersion).toBe('9007199254740993');
  expect(result.items?.[0]?.limit).toEqual([]);
});

// 预览保留十字段，嵌套 Choice 不得携带对象快照或伪造选择状态。
it('预览拣选协议字段和嵌套 Choice 并保留空对象列表', async () => {
  request.mockResolvedValue(allocationImpact);
  const allocations = useHcmAllocations();
  const result = await allocations.preview.mutateAsync(allocationPreviewInput);
  const choice: HcmScopeChoice = {
    dateFrom: '2026-12-18',
    dateTo: '2026-12-31',
    itemId: 'schedule.view',
    objectIds: [],
  };
  expectRequest(
    previewBody([choice]),
    'POST',
    '/admin/v1/hcm/allocations/preview',
  );
  expect(result).toBe(allocationImpact);
  expect(result.before).toEqual([]);
  expect(result.after).toEqual([]);
});

// 空 choices 是明确的角色保留但无数据输入，不能被省略。
it('预览显式保留空 choices 数组', async () => {
  request.mockResolvedValue(allocationImpact);
  const allocations = useHcmAllocations();
  await allocations.preview.mutateAsync({
    ...allocationPreviewInput,
    choices: [],
  });
  expectRequest(previewBody([]), 'POST', '/admin/v1/hcm/allocations/preview');
});

// 确认仅回传原请求和票据五字段，受理编号及版本保持字符串。
it('确认只提交五字段并原样返回字符串受理结果', async () => {
  const receipt: HcmAllocationReceipt = {
    action: 'REVOKE',
    guardVersion: '9007199254740993',
    recordId: '9007199254740999',
  };
  request.mockResolvedValue(receipt);
  const allocations = useHcmAllocations();
  const result = await allocations.change.mutateAsync(allocationConfirmInput);
  const body = JSON.stringify({
    action: 'REVOKE',
    requestKey: 'allocation-request-1',
    roleId: 7,
    ticket: 'allocation-ticket-1',
    userId: 12,
  });
  expectRequest(body, 'POST', '/admin/v1/hcm/allocations/change');
  expect(result).toBe(receipt);
  expect(result.recordId).toBe('9007199254740999');
});

// 本人范围不接收身份参数，空请求正文和字符串计数由生成客户端处理。
it('本人范围无参调用且不提交身份字段', async () => {
  request.mockResolvedValue(personalScopes);
  const allocations = useHcmAllocations();
  const result = await allocations.mine.mutateAsync();
  expectRequest(null, 'GET', '/admin/v1/hcm/my-scopes');
  expect(result).toBe(personalScopes);
  expect(result.total).toBe('9007199254740997');
});

// 原始错误直接透传，统一请求层只发生一次调用。
it('mutation 错误原样透传且不自动重试', async () => {
  const failure = new Error('synthetic-conflict');
  request.mockRejectedValue(failure);
  const allocations = useHcmAllocations();
  await expect(
    allocations.change.mutateAsync(allocationConfirmInput),
  ).rejects.toBe(failure);
  expect(request).toHaveBeenCalledTimes(1);
});

// 四个操作必须全部禁用自动重试和跨身份结果缓存。
it('分配 Hook 提供四个不自动重试且不缓存的 mutation', () => {
  const allocations = useHcmAllocations();
  expect(Object.keys(allocations)).toEqual([
    'read',
    'preview',
    'change',
    'mine',
  ]);
  expect(useMutationMock).toHaveBeenCalledTimes(4);
  // 逐项核对配置，避免某一个操作漏用统一语义。
  for (const [options] of useMutationMock.mock.calls) {
    expect(options).toEqual(
      expect.objectContaining({ gcTime: 0, retry: false }),
    );
  }
});
