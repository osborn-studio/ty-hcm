// 能读哪几项、哪个账套、多长时间。默认只给本人资料，不替本人多选。
import { expect, it } from 'vitest';

import {
  allowable,
  changeBook,
  decisionOf,
  firstChoice,
  normalCode,
  scopeRows,
  toggleScope,
} from '../choice';

// 两个账套的权限不同。
const one = {
  bookId: '11',
  name: '模拟一账套',
  scopes: ['todo:self', 'org:read', 'position:read'],
};
const two = { bookId: '22', name: '模拟二账套', scopes: ['todo:self'] };
const view = (profile: boolean, books: object[]) =>
  ({ books, profile }) as never;

// 默认给得最少，要多给由本人自己勾。
it('默认只勾本人资料，30 天', () => {
  expect(firstChoice(view(true, [one, two]))).toEqual({
    bookId: undefined,
    days: 30,
    scopes: ['profile:self'],
  });
  // 只有一个账套时先选好，另外三项仍不勾。
  expect(firstChoice(view(true, [one]))).toMatchObject({
    bookId: '11',
    scopes: ['profile:self'],
  });
  // 不能选本人资料时什么都不勾。
  expect(firstChoice(view(false, [one])).scopes).toEqual([]);
});

it('没有账套权限的人只有本人资料一项', () => {
  const rows = (books?: object[]) =>
    scopeRows({ books, profile: true } as never, undefined).map(
      ({ scope }) => scope,
    );
  expect(rows([])).toEqual(['profile:self']);
  expect(rows()).toEqual(['profile:self']);
  // 进得去账套，但三项都没有权限。
  expect(rows([{ ...one, scopes: [] }])).toEqual(['profile:self']);
  expect(scopeRows(view(false, []), undefined)).toEqual([]);
});

it('没选账套时另外三项不能勾，选了以后只能勾这个账套有的', () => {
  const locked = (bookId?: string) =>
    scopeRows(view(true, [one, two]), bookId)
      .filter(({ disabled }) => disabled)
      .map(({ scope }) => scope);
  expect(locked()).toEqual(['todo:self', 'org:read', 'position:read']);
  expect(locked('11')).toEqual([]);
  expect(locked('22')).toEqual(['org:read', 'position:read']);
});

// 服务器以后多给的项目，页面不认识就不显示。
it('不认识的项目不显示', () => {
  const odd = { ...one, scopes: ['todo:self', 'pay:read'] };
  const shown = scopeRows(view(true, [odd]), '11').map(({ scope }) => scope);
  expect(shown).toEqual(['profile:self', 'todo:self']);
});

it('换账套时，新账套没有的项自动取消并说出是哪几项', () => {
  const all = ['profile:self', 'todo:self', 'org:read', 'position:read'];
  const before = { bookId: '11', days: 7, scopes: all };
  expect(changeBook(view(true, [one, two]), before, '22')).toEqual({
    choice: { bookId: '22', days: 7, scopes: ['profile:self', 'todo:self'] },
    dropped: ['org:read', 'position:read'],
  });
  // 换到权限更多的账套，不自动多选。
  const small = { bookId: '22', days: 7, scopes: ['todo:self'] };
  expect(changeBook(view(true, [one, two]), small, '11')).toEqual({
    choice: { ...small, bookId: '11' },
    dropped: [],
  });
});

it('勾选和取消，顺序固定', () => {
  const choice = { bookId: '11', days: 30, scopes: ['org:read'] };
  const added = toggleScope(choice, 'profile:self', true);
  expect(added.scopes).toEqual(['profile:self', 'org:read']);
  expect(toggleScope(added, 'org:read', false).scopes).toEqual([
    'profile:self',
  ]);
  // 重复勾选不会多出一份。
  expect(toggleScope(added, 'org:read', true).scopes).toHaveLength(2);
});

// 账套里的项离开账套没有意义。
it('至少选一项才能允许，选了账套里的项必须有账套', () => {
  const choice = (scopes: string[], bookId?: string) =>
    allowable({ bookId, days: 30, scopes });
  expect(choice([])).toBe(false);
  expect(choice(['profile:self'])).toBe(true);
  expect(choice(['todo:self'])).toBe(false);
  expect(choice(['todo:self'], '11')).toBe(true);
});

// 只提交用得上的内容。
it('只读本人资料时不带账套，拒绝时不带任何选择', () => {
  const choice = { bookId: '11', days: 30, scopes: ['profile:self'] };
  expect(decisionOf('BCDF-GHJL', 'ALLOW', choice)).toEqual({
    bookId: undefined,
    days: 30,
    decision: 'ALLOW',
    scopes: ['profile:self'],
    userCode: 'BCDF-GHJL',
  });
  // 多选一项时才带上账套。
  const wider = { ...choice, scopes: ['todo:self'] };
  expect(decisionOf('BCDF-GHJL', 'ALLOW', wider).bookId).toBe('11');
  expect(decisionOf('BCDF-GHJL', 'DENY', wider)).toEqual({
    bookId: undefined,
    days: undefined,
    decision: 'DENY',
    scopes: undefined,
    userCode: 'BCDF-GHJL',
  });
});

// 手抄的短码写法不一，都要认得。
it.each([
  ['BCDF-GHJL', 'BCDF-GHJL'],
  [' bcdf ghjl ', 'BCDF-GHJL'],
  ['bcdfghjl', 'BCDF-GHJL'],
  // 中文输入法可能打出全角字母和横线。
  ['ＢＣＤＦ－ＧＨＪＬ', 'BCDF-GHJL'],
  ['BCDF—GHJL', 'BCDF-GHJL'],
  // 不完整的不发给服务器，免得算作输错一次。
  ['BCDF-GHJ', undefined],
  ['BCDF-GHJLM', undefined],
  ['BCDF-1234', undefined],
  ['', undefined],
])('短码 %j 整理成 %j', (raw, code) => {
  expect(normalCode(raw)).toBe(code);
});
