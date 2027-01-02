// 组织来源只允许填入当前可授的同类型稳定对象，可见名称和业务编码都不能代替标识。
import { expect, it } from 'vitest';

import { endLimit, hasScope, periodState, prefill } from '../member-scope';
import { draftEdited, markOpened, scopeDraft } from '../user-scope';

const store = {
  id: 4,
  type: 'DIVISION',
  status: 'ON',
  name: '滨江店',
  code: 'BJ01',
  history: { kind: 'STORE' } as never,
};
const object = { id: 'bj', key: '4', name: '滨江店', kind: 'STORE', group: '' };
const until = '2099-01-01T00:00:00Z';
const item = {
  id: 'read',
  name: '查看',
  objects: [object],
  usable: true,
  limit: ['bj'],
  selected: [],
  until,
  dateFrom: '',
  dateTo: '',
};
const view = {
  context: undefined,
  roleId: 5,
  roleName: '店长',
  userId: 4,
  assigned: false,
  sourceVersion: 'ux',
  guardVersion: '2',
  from: '',
  until: '',
  items: [item],
};
it('只匹配当前核准的唯一事项，名称相同、编码相同、跨类型及无权均不能预填', () => {
  const draft = scopeDraft(view, 'ASSIGN');
  expect(prefill(draft, store)).toBe(true);
  expect(draft.groups[0]?.ids).toEqual(['bj']);
  expect(hasScope(draft)).toBe(true);
  expect(endLimit(draft)).toBe(Date.parse(until));
  for (const entry of [
    { ...item, limit: [] },
    { ...item, usable: false },
    { ...item, objects: [{ ...object, key: 'BJ01' }] },
    { ...item, objects: [{ ...object, kind: 'DEPARTMENT' }] },
  ]) {
    const bad = scopeDraft({ ...view, items: [entry] }, 'ASSIGN');
    expect(prefill(bad, store)).toBe(false);
    expect(hasScope(bad)).toBe(false);
  }
});
it('已分配和多个可授事项不默认扩大权限，截止取本人所选事项上限的交集', () => {
  const draft = scopeDraft(
    {
      ...view,
      items: [item, { ...item, id: 'edit', until: '2098-01-01T12:30:00Z' }],
    },
    'ASSIGN',
  );
  expect(prefill(draft, store)).toBe(false);
  expect(endLimit(draft)).toBeUndefined();
  for (const group of draft.groups) group.ids = ['bj'];
  expect(endLimit(draft)).toBe(Date.parse('2098-01-01T12:30:00Z'));
  expect(
    prefill(scopeDraft({ ...view, assigned: true }, 'ASSIGN'), store),
  ).toBe(false);
  expect(prefill(scopeDraft(view, 'REVOKE'), store)).toBe(false);
});
it('以服务端核定时刻区分预约、在期、期满和已撤销，不把有效分配直接表述为可访问', () => {
  const at = '2026-12-20T10:00:00Z';
  const later = '2026-12-20T11:00:00Z';
  expect(periodState({ from: later, until }, at)).toBe('futureGrant');
  expect(periodState({ from: at, until }, at)).toBe('currentGrant');
  expect(periodState({ until: at }, at)).toBe('expiredGrant');
  expect(periodState({ revokedAt: at, until }, at)).toBe('revokedGrant');
});

// 相差一个纳秒的时点在同一毫秒内仍可区分。
it('撤销和终止标签使用服务端时点的全部精度', () => {
  const at = '2026-12-31T08:00:00.000000001Z';
  const later = '2026-12-31T08:00:00.000000002Z';
  expect(periodState({ revokedAt: later }, at)).toBe('currentGrant');
  expect(periodState({ until: later }, at)).toBe('currentGrant');
  expect(periodState({ from: later }, at)).toBe('futureGrant');
});

// 本人重新勾选后的范围。
function pick(draft: ReturnType<typeof scopeDraft>, ids: string[]) {
  draft.groups = draft.groups.map((group) => ({ ...group, ids }));
}

// 勾选先后不同但范围一样，不算更改。没有记过初值的草稿一律算更改。
it('和打开时比较范围，只看内容不看勾选先后', () => {
  const pair = { ...item, limit: ['bj', 'wl'], selected: ['bj', 'wl'] };
  const draft = scopeDraft({ ...view, items: [pair] }, 'ASSIGN');
  expect(draftEdited(draft)).toBe(true);
  markOpened(draft);
  expect(draftEdited(draft)).toBe(false);
  for (const [ids, edited] of [
    [['wl', 'bj'], false],
    [['bj'], true],
    [['bj', 'wl', 'xh'], true],
  ] as const) {
    pick(draft, [...ids]);
    expect(draftEdited(draft)).toBe(edited);
  }
  pick(draft, ['bj', 'wl']);
  // 改用可授权上限会改变截止，照样算更改。
  draft.useLimit = true;
  expect(draftEdited(draft)).toBe(true);
});
it('从组织带出的范围是页面填的，取消勾选才算更改', () => {
  const draft = scopeDraft(view, 'ASSIGN');
  expect(prefill(draft, store)).toBe(true);
  markOpened(draft);
  expect(draftEdited(draft)).toBe(false);
  pick(draft, []);
  expect(draftEdited(draft)).toBe(true);
});
