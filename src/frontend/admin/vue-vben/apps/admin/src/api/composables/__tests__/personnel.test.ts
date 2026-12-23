// 真实生成客户端只替换末端传输，验证会话门禁和序列化。
import { expect, it, vi } from 'vitest';

import { createEnterprisePersonnelClient } from '../../generated/hcm/admin/service/v1';
import { createPersonnelApi, rosterDeadline } from '../personnel';

// 传输只保存合成参数，绝不联网。
const unary = vi.fn();
const client = createEnterprisePersonnelClient({ unary } as never);
const api = createPersonnelApi(client, () => true);

// 没有选账不能读取能力。
it('未选账拒绝请求，已选账使用无请求体的 GET', async () => {
  const blocked = createPersonnelApi(client, () => false);
  await expect(blocked.PersonnelCapabilities()).rejects.toMatchObject({
    code: 403,
  });
  expect(unary).not.toHaveBeenCalled();
  unary.mockResolvedValueOnce({ items: [] });
  await expect(api.PersonnelCapabilities()).resolves.toEqual({ items: [] });
  expect(unary).toHaveBeenCalledWith(
    '/admin/v1/enterprise-personnel/capabilities',
    'GET',
    null,
    expect.anything(),
  );
});

// 单份授权必须包含明确的范围和有效期。
it('逐项检验动作、范围和有效期，拒绝拼接或过期', () => {
  const until = '2027-01-01T00:00:00+08:00';
  const row = { action: 'roster', objectId: 'A', until };
  const end = Date.parse(until);
  expect(rosterDeadline([row], end - 1)).toBe(end);
  expect(rosterDeadline([row], end)).toBe(0);
  // 缺字段以及没有时区的本地日期均不接受。
  for (const part of [
    { action: 'note' },
    { objectId: ' ' },
    { until: '2028-01-01' },
    { until: 'bad' },
  ]) {
    expect(rosterDeadline([{ ...row, ...part }], end - 1)).toBe(0);
  }
});

// 保留字符串编号、空值语义和原始快照。
it('只发送对应的名单与详情请求，禁止隐式透传身份', async () => {
  const query = {
    day: '2026-12-23',
    staffNo: '0007',
    page: 1,
    size: 20,
    descending: false,
  };
  const reply = {
    items: [{ employmentNo: '9007199254740993' }],
    people: 0,
    snapshot: 'S',
  };
  unary.mockResolvedValue(reply);
  expect(await api.PersonnelRoster(query)).toEqual(reply);
  expect(unary).toHaveBeenLastCalledWith(
    '/admin/v1/enterprise-personnel/roster/list',
    'POST',
    JSON.stringify(query),
    expect.anything(),
  );
  // 详情仅接受原查询与行键。
  const target = { key: 'K', query: { ...query, snapshot: 'S' } };
  expect(await api.PersonnelDetail(target)).toEqual(reply);
  expect(unary).toHaveBeenLastCalledWith(
    '/admin/v1/enterprise-personnel/roster/detail',
    'POST',
    JSON.stringify(target),
    expect.anything(),
  );
  expect(api).not.toHaveProperty('SavePersonnelNote');
});

// 传入的多余字段不得进入请求。
it('拒绝冒用身份、非授权筛选和不完整详情，切账后拒绝发送', async () => {
  const query = { day: '2026-12-23', page: 1, size: 20 };
  unary.mockClear();
  for (const extra of [
    { bookId: 'B' },
    { actor: 'A' },
    { name: '掩码' },
    { orderBy: 'name' },
  ]) {
    await expect(
      api.PersonnelRoster({ ...query, ...extra }),
    ).rejects.toMatchObject({ code: 400 });
  }
  await expect(api.PersonnelDetail({ key: 'K', query })).rejects.toMatchObject({
    code: 400,
  });
  await expect(
    createPersonnelApi(client, () => false).PersonnelRoster(query),
  ).rejects.toMatchObject({ code: 403 });
  expect(unary).not.toHaveBeenCalled();
});

// 统一传输的正文异常、认证拦截及取消应分开处理。
it('错误分类无原文，未授权、快照冲突与断网分别处理', async () => {
  const { personnelFailure } = await import('../personnel');
  for (const code of [400, 401, 403, 404, 409, 429, 503]) {
    expect(personnelFailure({ code, message: '隐私' })).toBe(code);
  }
  // 仅按已知的错误结构分类。
  expect(personnelFailure({ __handledByAuthInterceptor: true })).toBe(401);
  expect(personnelFailure({ name: 'AbortError' })).toBe('cancelled');
  expect(personnelFailure(new Error('断开'))).toBe('network');
  expect(personnelFailure({ code: 500 })).toBe(503);
});

// 按最早有效截止整体重读，过期行不得续用。
it('多范围按最早截止重验，输入错误在传输前阻断', async () => {
  const row = {
    action: 'roster',
    objectId: 'A',
    until: '2027-01-01T00:00:00Z',
  };
  const end = Date.parse(row.until);
  expect(
    rosterDeadline([{ ...row, until: '2028-01-01T00:00:00Z' }, row], end - 1),
  ).toBe(end);
  // 错误分页或快照不应触发无界查询。
  const q = { day: '2026-12-23', page: 1, size: 20 };
  unary.mockClear();
  for (const invalid of [
    { page: 0 },
    { size: 101 },
    { page: 2 },
    { month: '2026-12' },
    { grain: 'x' },
    { view: 'x' },
  ]) {
    await expect(
      api.PersonnelRoster({ ...q, ...invalid }),
    ).rejects.toMatchObject({ code: 400 });
  }
  expect(unary).not.toHaveBeenCalled();
});
