import type { UserEdit, UserEditor } from '../enterprise-users';

// 消费端在生成类型、实际请求与边界校验三处防止精度或授权依据丢失。
import type {
  HcmAllocationImpact,
  HcmAllocationView,
  HcmPersonalScope,
  HcmPersonalScopes,
} from '#/api';

import { expect, expectTypeOf, it, vi } from 'vitest';

import { enterpriseUsers } from '../enterprise-users';
import { grantCount, grantRole, sameGrantBook } from '../grant-contract';
import { myHcmScopes, readHcmAllocations } from '../hcm-allocations';

// 保留生成客户端，从统一请求层观察真实序列化。
const send = vi.hoisted(() => vi.fn());
vi.mock('../../../transport/rest', () => ({ requestApi: send }));

// 三个读取的账套上下文使用同一个生成结构。
type Clock = NonNullable<HcmPersonalScopes['context']>;
type Review = NonNullable<HcmAllocationImpact['review']>;

// 核验新增的读取和核对字段，以及两类不同精度的角色编号。
it('三个读取和预演可直接消费新契约', () => {
  expectTypeOf<HcmAllocationView['context']>().toEqualTypeOf<
    Clock | undefined
  >();
  expectTypeOf<UserEditor['context']>().toEqualTypeOf<Clock | undefined>();
  expectTypeOf<Review['context']>().toEqualTypeOf<Clock | undefined>();
});

// 读取与整单预览的角色、业务日分别保持各自线传精度。
it('角色和日期不做浮点或本地日期转换', () => {
  expectTypeOf<Review['roleId']>().toEqualTypeOf<number | undefined>();
  expectTypeOf<HcmPersonalScope['roleId']>().toEqualTypeOf<
    string | undefined
  >();
  expectTypeOf<HcmPersonalScope['dateFrom']>().toEqualTypeOf<
    string | undefined
  >();
  expectTypeOf<HcmPersonalScope['dateTo']>().toEqualTypeOf<
    string | undefined
  >();
});

// 生成客户端必须原样保留合法的线传大整数与独立来源。
it('本人接口不夹带身份，不合并同名、同店的两条范围', async () => {
  const row = { itemId: 'view', objectId: 'a', roleId: '9007199254740993' };
  const result = { items: [row, { ...row, roleId: '0' }], total: '2' };
  send.mockResolvedValueOnce(result);
  expect(await myHcmScopes()).toEqual(result);
  expect(send).toHaveBeenLastCalledWith({
    body: null,
    method: 'GET',
    path: '/admin/v1/hcm/my-scopes',
  });
});

// 核对角色候选、用户编辑路由不出现额外客户端字段。
it('角色候选及已有用户读取只传获准的编号', async () => {
  const raw = { guardVersion: '9007199254740993' };
  send.mockResolvedValueOnce(raw).mockResolvedValueOnce(raw);
  expect(await readHcmAllocations({ roleId: 7, userId: 3 })).toEqual(raw);
  expect(send).toHaveBeenLastCalledWith({
    body: null,
    method: 'GET',
    path: '/admin/v1/hcm/allocations?roleId=7&userId=3',
  });
  expect(await enterpriseUsers.ReadEditor({ userId: 3 })).toEqual(raw);
  expect(send).toHaveBeenLastCalledWith({
    body: null,
    method: 'GET',
    path: '/admin/v1/enterprise-users/editor?userId=3',
  });
});

// 字符串计数不能被空、缺省、溢出、浮点或非规范十进制冒充。
it.each([
  undefined,
  null,
  '',
  ' 1',
  '-1',
  '01',
  '1e3',
  '18446744073709551616',
  0,
])('异常计数 %s 不得显示为零', (bad) => {
  expect(grantCount(bad)).toBeUndefined();
});

// 只按有效字符串编号核对账套，缺少上下文不得补默认值。
it('零计数、uint64 上界与大编号不丢失精度', () => {
  expect(grantCount('0')).toBe('0');
  expect(grantCount('18446744073709551615')).toBe('18446744073709551615');
  const id = '9007199254740993';
  expect(sameGrantBook(id, id)).toBe(true);
  expect(sameGrantBook('9007199254740992', id)).toBe(false);
  expect(sameGrantBook('0', '0')).toBe(false);
  expect(sameGrantBook(undefined, undefined)).toBe(false);
});

// 禁止把重复、字符串、负数或越界的分配角色送入整单。
it('角色请求只接收唯一正 uint32', () => {
  expect(grantRole([1, 4_294_967_295])).toBe(true);
  for (const ids of [[1, 1], [0], ['7'], [-1], [1.5], [4_294_967_296]]) {
    expect(grantRole(ids)).toBe(false);
  }
});

// 确认与预演共用同一请求，禁止把展示依据写回。
const application: UserEdit = {
  accountVersion: '9007199254740993',
  administrator: undefined,
  allocations: [],
  directory: {
    data: undefined,
    expectedVersion: '2',
    id: 3,
    requestKey: 'sample-03',
    updateMask: [],
  },
  guardVersion: '9007199254740995',
  identityAction: undefined,
  personKey: undefined,
  reason: '核对生成客户端字段',
};

// 测试生成传输层，无真实业务受理。缺省的字段按 JSON 原样省略。
it('预演的结构化结果不进入确认正文', async () => {
  const review = {
    roleId: 7,
    context: { bookId: '9007199254740993', timeZone: 'Asia/Shanghai' },
  };
  const snapshot = { allocations: [{ review }] };
  send
    .mockResolvedValueOnce(snapshot)
    .mockResolvedValueOnce({ id: 3, version: '3' });
  const result = await enterpriseUsers.PreviewEditor(application);
  expect(result.allocations?.[0]?.review).toEqual(review);
  const body = JSON.stringify(application);
  expect(send).toHaveBeenLastCalledWith({
    body,
    method: 'POST',
    path: '/admin/v1/enterprise-users/editor/preview',
  });
  await enterpriseUsers.ApplyEditor(application);
  expect(send).toHaveBeenLastCalledWith({
    body,
    method: 'POST',
    path: '/admin/v1/enterprise-users/editor/apply',
  });
});
