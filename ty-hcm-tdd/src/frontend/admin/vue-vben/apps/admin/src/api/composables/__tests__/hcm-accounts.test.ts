// 验证账号客户端只调用已验收的生成接口，并剔除企业、账套和敏感夹带字段。
import { beforeEach, expect, it, vi } from 'vitest';

import {
  type HcmAccountChange,
  type HcmAccountConfirm,
  type HcmAccountFilter,
  type HcmAccountPeopleFilter,
  useHcmAccounts,
} from '#/api';

type TestMutationOptions = {
  gcTime?: number;
  mutationFn: (input: unknown) => unknown;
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
    // 保留 mutationFn 的真实调用，同时记录 Hook 的缓存和重试配置。
    useMutation: (options: TestMutationOptions) => {
      useMutationMock(options);
      return { mutateAsync: options.mutationFn };
    },
  };
});
vi.mock('../../../transport/rest', () => ({ requestApi: request }));

// 列表夹带企业和排序条件，用于验证五字段白名单。
const accountFilterInput = {
  bookId: '8',
  orderBy: '-createdAt',
  page: 2,
  pageSize: 20,
  query: ' a b ',
  roleId: 7,
  status: 'NORMAL',
  tenantId: 99,
} as HcmAccountFilter;

// 人员查询夹带企业、人员键和核准证据，用于验证三字段白名单。
const accountPeopleInput = {
  bookId: '8',
  evidenceRef: 'synthetic-evidence',
  page: 1,
  pageSize: 50,
  personKey: 'P-001',
  query: ' P 001 ',
  tenantId: 99,
} as HcmAccountPeopleFilter;

// 预览输入包含九个协议字段以及必须剔除的伪造票据和证据。
const accountChangeInput = {
  action: 'CREATE',
  bookId: '8',
  evidenceRef: 'synthetic-evidence',
  expectedVersion: '3',
  guardVersion: 'forged-guard',
  id: 12,
  password: 'already-encrypted',
  personKey: 'P-001',
  realname: '合成用户',
  reason: '创建合成账号',
  requestKey: 'request-001',
  tenantId: 99,
  ticket: 'forged-ticket',
  username: 'synthetic-user',
} as HcmAccountChange;

// 确认输入模拟原编辑对象，验证口令和业务字段不能透传。
const accountConfirmInput = {
  action: 'BIND',
  bookId: '8',
  evidenceRef: 'synthetic-evidence',
  expectedVersion: '3',
  id: 12,
  password: 'must-not-be-forwarded',
  personKey: 'P-001',
  realname: '合成用户',
  reason: '关联已核准人员',
  requestKey: 'request-001',
  tenantId: 99,
  ticket: 'preview-ticket',
  username: 'synthetic-user',
} as HcmAccountConfirm;

// 预览正文严格对应九个协议字段。
const previewBody = JSON.stringify({
  action: 'CREATE',
  expectedVersion: '3',
  id: 12,
  password: 'already-encrypted',
  personKey: 'P-001',
  realname: '合成用户',
  reason: '创建合成账号',
  requestKey: 'request-001',
  username: 'synthetic-user',
});

// 确认正文严格对应四个冻结预览字段。
const confirmBody = JSON.stringify({
  action: 'BIND',
  id: 12,
  requestKey: 'request-001',
  ticket: 'preview-ticket',
});

beforeEach(() => {
  request.mockReset();
  useMutationMock.mockClear();
});

/** 核对生成客户端经过统一请求层发送的路径、方法和正文。 */
function expectRequest(body: null | string, method: string, path: string) {
  expect(request).toHaveBeenCalledWith({ body, method, path });
}

// 列表只能提交协议中的分页和筛选字段。
it('账号列表使用生成路由并去除企业、账套和额外条件', async () => {
  request.mockResolvedValue({ items: [], total: '0' });
  const accounts = useHcmAccounts();
  await accounts.list.mutateAsync(accountFilterInput);
  expect(useMutationMock).toHaveBeenCalledWith(
    expect.objectContaining({ gcTime: 0, retry: false }),
  );
  expectRequest(
    null,
    'GET',
    '/admin/v1/hcm/accounts?page=2&pageSize=20&query=a%20b&status=NORMAL&roleId=7',
  );
});

// 详情只以账号编号构造生成接口的路径参数。
it('账号详情使用生成路由且只提交账号编号', async () => {
  request.mockResolvedValue({ id: 12 });
  const accounts = useHcmAccounts();
  await accounts.detail.mutateAsync(12);
  expectRequest(null, 'GET', '/admin/v1/hcm/accounts/12');
});

// 人员候选只提交分页和搜索词，核准证据不得来自浏览器。
it('人员查询使用生成路由并去除企业、账套和人员证据', async () => {
  request.mockResolvedValue({ items: [], total: '0' });
  const accounts = useHcmAccounts();
  await accounts.people.mutateAsync(accountPeopleInput);
  expectRequest(
    null,
    'GET',
    '/admin/v1/hcm/account-people?page=1&pageSize=50&query=P%20001',
  );
});

// 预览保留九个协议字段，页面传入的口令必须已完成平台加密。
it('账号预览仅提交九字段白名单并去除票据和敏感证据', async () => {
  request.mockResolvedValue({ ticket: 'preview-ticket' });
  const accounts = useHcmAccounts();
  await accounts.preview.mutateAsync(accountChangeInput);
  expectRequest(previewBody, 'POST', '/admin/v1/hcm/accounts/preview');
});

// 确认只回传冻结预览的四个字段，不能用原对象替换预览内容。
it('账号确认仅提交四字段并去除口令、人员证据和预览内容', async () => {
  request.mockResolvedValue({ id: 12, status: 'NORMAL' });
  const accounts = useHcmAccounts();
  await accounts.change.mutateAsync(accountConfirmInput);
  expectRequest(confirmBody, 'POST', '/admin/v1/hcm/accounts/change');
});

// 五个操作都必须禁用自动重试和结果缓存。
it('账号 Hook 提供五个不自动重试且不缓存的 mutation', () => {
  const accounts = useHcmAccounts();
  expect(Object.keys(accounts)).toEqual([
    'list',
    'detail',
    'people',
    'preview',
    'change',
  ]);
  expect(useMutationMock).toHaveBeenCalledTimes(5);
  // 逐项检查构造参数，防止某个操作漏用统一配置。
  for (const [options] of useMutationMock.mock.calls) {
    expect(options).toEqual(
      expect.objectContaining({ gcTime: 0, retry: false }),
    );
  }
});
