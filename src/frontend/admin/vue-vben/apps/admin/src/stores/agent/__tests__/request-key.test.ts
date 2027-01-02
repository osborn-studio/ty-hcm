// 同样的内容重试用同一个编号，服务器才认得出是同一次。
import { expect, it } from 'vitest';

import { requestKeys } from '../request-key';

it('内容相同时编号不变，内容变了换新的', () => {
  const { keyOf } = requestKeys();
  const first = keyOf({ days: 30, scopes: ['profile:self'] });
  expect(first).toMatch(/^[\da-f-]{36}$/);
  expect(keyOf({ days: 30, scopes: ['profile:self'] })).toBe(first);
  // 同一个编号配不同内容会被服务器拒绝。
  const other = keyOf({ days: 7, scopes: ['profile:self'] });
  expect(other).not.toBe(first);
});

// 服务器说编号已经用在别的内容上，再用它只会一直被拒绝。
it('编号作废后，同样的内容也换新的', () => {
  const { keyOf, renew } = requestKeys();
  const first = keyOf({ id: '1' });
  renew();
  expect(keyOf({ id: '1' })).not.toBe(first);
});

it('每个页面各用各的，不会串号', () => {
  const keys = [requestKeys(), requestKeys()].map(({ keyOf }) =>
    keyOf({ id: '1' }),
  );
  expect(keys[0]).not.toBe(keys[1]);
});
