// 选择前的登录、收藏和旧路径都必须落在后端限定的入口。
import { expect, it } from 'vitest';

import { bookRoute } from '../book-route';

it('待选时只能进入账套入口，旧版和已选会话不受影响', () => {
  const active = ['hcm:books:enabled'];
  const books = '/app/books';
  expect(bookRoute('/hcm/accounts', active, books)).toBe(books);
  expect(bookRoute('/app/workbench', active, books)).toBe(books);
  expect(
    bookRoute(
      '/app/workbench',
      [...active, 'hcm:books:required'],
      '/app/workbench',
    ),
  ).toBe(books);
  // 旧系统及已选入口不受影响。
  expect(bookRoute(books, active, books)).toBeUndefined();
  expect(bookRoute('/app/workbench', [], books)).toBeUndefined();
  expect(
    bookRoute('/app/opm/org_unit', active, '/app/workbench'),
  ).toBeUndefined();
});
