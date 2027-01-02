// 新建只列出后端允许发起、又有对应页面的事项。
import { expect, it } from 'vitest';

import { startItems } from '../shell/start';

const pages = [
  '/app/personnel',
  '/app/personnel/entry',
  '/app/personnel/move',
  '/app/personnel/exit',
];
const keys = (actions: string[], from = pages) =>
  startItems(actions, from).map((item) => item.key);

it.each([
  ['全部可发起', ['entry', 'transfer', 'exit', 'enroll_submit'], pages],
  ['只有查看权', ['roster', 'export'], []],
])('%s', (_name, actions, expected) => {
  expect(startItems(actions, pages)).toHaveLength(expected.length);
});

it('任一种异动资格都能发起异动，只出现一次', () => {
  expect(keys(['regularize', 'pay_change'])).toEqual(['move']);
});

it('有资格但没有下发页面时不出现', () => {
  expect(keys(['entry', 'exit'], ['/app/personnel/entry'])).toEqual(['entry']);
});

it('地址带上要打开的事项', () => {
  expect(startItems(['entry', 'exit'], pages).map((item) => item.to)).toEqual([
    { path: '/app/personnel/entry', query: { kind: 'new' } },
    { path: '/app/personnel/exit', query: { kind: 'exit' } },
  ]);
});
