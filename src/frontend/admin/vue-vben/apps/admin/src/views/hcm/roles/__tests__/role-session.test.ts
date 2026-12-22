// 预览和提交不得改变请求键、字段快照或修订号。
import { expect, it } from 'vitest';

import {
  latestPage,
  makeChange,
  reviewChange,
  reviewExpired,
} from '../role-session';

const fields = { name: '门店主管', description: '协调门店员工', reason: '' };

// 确认可直接重试同一命令，不重新生成标识。
it('新建先预览，确认时仅加上原始授权版本', () => {
  const draft = makeChange('CREATE', fields);
  expect(draft).toMatchObject({ expectedVersion: '0', id: 0 });
  const review = reviewChange(draft, '9007199254740993');
  expect(review.command).toEqual({
    ...draft,
    guardVersion: '9007199254740993',
  });
  expect(review.command.requestKey).toBeTruthy();
  expect(makeChange('CREATE', fields).requestKey).not.toBe(draft.requestKey);
});

// 更新已有角色版本时保留 64 位精度。
it('修改保留原角色和版本，预览到期前需要及时确认', () => {
  const request = makeChange('EDIT', fields, {
    id: 9,
    version: '9007199254740993',
  });
  expect(request.expectedVersion).toBe('9007199254740993');
  const review = reviewChange(request, '2');
  expect(reviewExpired(review, review.expiresAt - 1)).toBe(false);
  expect(reviewExpired(review, review.expiresAt)).toBe(true);
});

// 晚到响应不能覆盖最近一次查询，撤权后任何旧结果都不得回显。
it('分页只采用最近一次结果，并能在会话结束后清屏', () => {
  const pages = latestPage<string>();
  const old = pages.begin();
  const current = pages.begin();
  const recent = { items: ['可见结果'], total: '1' };
  expect(pages.accept(current, recent)).toEqual(recent);
  expect(pages.accept(old, { items: ['早先请求'], total: '1' })).toEqual(
    recent,
  );
  pages.clear();
  expect(pages.accept(current, recent)).toEqual({ items: [], total: '0' });
});
