import { describe, expect, it } from 'vitest';

import { change, initial, pageTotal } from '../model';

describe('holo 目录提交边界', () => {
  it('只改姓名不会覆盖关系或提交系统字段', () => {
    const old = {
      id: 3,
      version: '24',
      roleIds: [1, 2],
      username: 'guest',
      realname: '甲',
    };
    const out = change(
      'user',
      old,
      {
        ...old,
        roleIds: [2, 1],
        username: 'ignored',
        realname: '乙',
        password: 'ignored',
      },
      'op',
    );
    expect(out).toEqual({
      id: 3,
      expectedVersion: '24',
      data: { realname: '乙' },
      requestKey: 'op',
      updateMask: ['realname'],
    });
  });
  it('清空集合是显式更新，未变更时不应写入', () => {
    const old = { id: 7, version: '3', permissionIds: [1] };
    expect(
      change('role', old, { ...old, permissionIds: [] }, 'op')?.updateMask,
    ).toEqual(['permissionIds']);
    expect(change('role', old, { ...old }, 'op')).toBeUndefined();
  });
  it('新建组织不提交主键或版本，保留显式零值', () => {
    const out = change(
      'org',
      {},
      { ...initial('org'), id: 9, version: '3' },
      'op',
    );
    expect(out).toEqual({
      requestKey: 'op',
      data: { type: 'COMPANY', status: 'ON', sortOrder: 0 },
    });
  });
  it('总数展示保留精度，分页控件限制在安全整数', () => {
    expect(pageTotal('9007199254740993')).toEqual({
      text: '9007199254740993',
      size: Number.MAX_SAFE_INTEGER,
    });
    expect(pageTotal()).toEqual({ text: '0', size: 0 });
  });
});
