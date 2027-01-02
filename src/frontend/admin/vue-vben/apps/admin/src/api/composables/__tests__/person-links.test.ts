// 对应员工的六个接口：地址、正文和失败原因。姓名、工号和原因只能在正文里。
import { beforeEach, expect, it, vi } from 'vitest';

import {
  approveLink,
  findLinkPeople,
  LINK_REASONS,
  linkReason,
  listLinks,
  returnLink,
  submitLink,
  withdrawLink,
} from '../person-links';

const send = vi.hoisted(() => vi.fn());
vi.mock('#/transport/rest', () => ({ requestApi: send }));
beforeEach(() => {
  send.mockReset();
  send.mockResolvedValue({});
});
const base = '/admin/v1/enterprise-users/links';

// 每个接口一行：调用、方法、地址和正文。
it.each([
  [
    () =>
      findLinkPeople({ page: 1, pageSize: 20, query: '甲', source: 'LIST' }),
    'POST',
    `${base}/candidates`,
    { page: 1, pageSize: 20, query: '甲', source: 'LIST' },
  ],
  [
    () =>
      submitLink({
        accountVersion: '7',
        reason: '入职',
        ref: 'r',
        requestKey: 'k',
        source: 'ROSTER',
        userId: 12,
      }),
    'POST',
    `${base}/submit`,
    {
      accountVersion: '7',
      reason: '入职',
      ref: 'r',
      requestKey: 'k',
      source: 'ROSTER',
      userId: 12,
    },
  ],
  [
    () => approveLink({ acceptNameDifference: true, id: '9', revision: 'v' }),
    'POST',
    `${base}/approve`,
    { acceptNameDifference: true, id: '9', revision: 'v' },
  ],
  [
    () => returnLink({ id: '9', reason: '选错人' }),
    'POST',
    `${base}/return`,
    { id: '9', reason: '选错人' },
  ],
  [() => withdrawLink('9'), 'POST', `${base}/withdraw`, { id: '9' }],
] as const)('请求 %#', async (call, method, path, body) => {
  await call();
  const sent = send.mock.calls[0]?.[0];
  expect([sent.method, sent.path]).toEqual([method, path]);
  expect(JSON.parse(sent.body)).toEqual(body);
});

it('清单只有视图和页码进网址', async () => {
  await listLinks({ page: 2, pageSize: 20, view: 'DONE' });
  expect(send).toHaveBeenCalledWith({
    body: null,
    method: 'GET',
    path: `${base}?view=DONE&page=2&pageSize=20`,
  });
});

it('只认接口文件里的失败原因', () => {
  expect(LINK_REASONS).toHaveLength(16);
  expect(linkReason({ reason: 'PERSON_LINK_TAKEN' })).toBe('PERSON_LINK_TAKEN');
  for (const error of [{ reason: 'OTHER' }, new Error('network'), null])
    expect(linkReason(error)).toBe('');
});
