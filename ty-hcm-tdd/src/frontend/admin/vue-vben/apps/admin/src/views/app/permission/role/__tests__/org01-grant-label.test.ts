// 结构化预览按稳定键核对，合法零侧与缺行冲突分别处理。
import type {
  HcmAllocationImpact,
  HcmAllocationInput,
  HcmAllocationView,
} from '#/api';

import { describe, expect, it } from 'vitest';

import { resolveMemberReview, scopeName } from '../scope-label';

const view: HcmAllocationView = {
  assigned: true,
  context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
  from: '',
  guardVersion: '9',
  items: [
    {
      id: 'view',
      dateFrom: '',
      dateTo: '',
      limit: [],
      selected: [],
      until: '2026-12-31T10:00:00Z',
      usable: true,
      name: '排班查看',
      objects: [
        {
          id: 'a',
          name: '同名门店',
          group: '甲工资组',
          key: 'a',
          kind: 'STORE',
        },
        {
          id: 'b',
          name: '同名门店',
          group: '乙工资组',
          key: 'b',
          kind: 'STORE',
        },
      ],
    },
  ],
  roleId: 5,
  roleName: '排班核对员',
  sourceVersion: 'v1',
  until: '2026-12-31T10:00:00Z',
  userId: 3,
};
const input: HcmAllocationInput = {
  action: 'ASSIGN',
  choices: undefined,
  from: undefined,
  guardVersion: '9',
  reason: '调整',
  requestKey: 'request-1',
  roleId: 5,
  sourceVersion: 'v1',
  until: '2026-12-31T10:00:00Z',
  userId: 3,
};
const line = {
  dateFrom: '2026-12-31',
  dateTo: '2027-01-01',
  from: '',
  group: '甲工资组',
  immediate: true,
  itemId: 'view',
  itemName: '排班查看',
  objectId: 'a',
  objectName: '同名门店',
  until: '2026-12-31T10:00:00Z',
};
const review: NonNullable<HcmAllocationImpact['review']> = {
  action: 'ASSIGN',
  afterCount: 1,
  afterRows: [line],
  beforeCount: 0,
  beforeRows: [],
  context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
  roleId: 5,
  sourceVersion: 'v1',
};

describe('结构化成员预览', () => {
  it('新增原段和撤回拟授段允许省略零侧数组，即时起点允许为空', () => {
    expect(resolveMemberReview(input, review, view)).toMatchObject({
      after: [{ immediate: true, itemName: '排班查看' }],
      before: [],
    });
    expect(
      resolveMemberReview(
        { ...input, action: 'REVOKE' },
        {
          ...review,
          action: 'REVOKE',
          afterCount: 0,
          afterRows: undefined,
          beforeCount: 1,
          beforeRows: [line],
        },
        view,
      ),
    ).toMatchObject({ after: [], before: [{}] });
  });

  it('正计数缺行、行数矛盾和必要期限或业务日缺失均停止确认', () => {
    for (const bad of [
      { ...review, beforeRows: undefined, beforeCount: 1 },
      { ...review, afterRows: [], afterCount: 1 },
      { ...review, afterRows: [line, line], afterCount: 1 },
      { ...review, afterRows: [{ ...line, until: '' }] },
      { ...review, afterRows: [{ ...line, immediate: false }] },
      { ...review, afterRows: [{ ...line, dateTo: '2027-99-99' }] },
      { ...review, afterCount: 2, afterRows: [line, line] },
      { ...review, afterRows: [{ ...line, until: '2026-12-31 10:00' }] },
      { ...review, afterRows: [{ ...line, dateFrom: '' }] },
      { ...review, afterRows: [{ ...line, dateTo: '' }] },
    ]) {
      expect(resolveMemberReview(input, bad, view)).toBeUndefined();
    }
  });

  it('角色、动作、目录版本、账套或时区不一致均停止确认', () => {
    for (const bad of [
      { ...review, roleId: 6 },
      { ...review, action: 'REVOKE' },
      { ...review, sourceVersion: 'v2' },
      {
        ...review,
        context: { bookId: '2', timeZone: 'Asia/Shanghai', evaluatedAt: '' },
      },
      { ...review, context: { bookId: '1', timeZone: 'UTC', evaluatedAt: '' } },
      { ...review, context: undefined },
    ]) {
      expect(resolveMemberReview(input, bad, view)).toBeUndefined();
    }
  });

  it('缺名只按同版稳定键唯一映射，同名对象不会串组或串人', () => {
    const unnamed = {
      ...review,
      afterRows: [
        {
          ...line,
          itemName: '',
          objectId: 'b',
          objectName: '',
          group: '乙工资组',
        },
      ],
    };
    expect(resolveMemberReview(input, unnamed, view)?.after[0]).toMatchObject({
      itemName: '排班查看',
      objectId: 'b',
      objectName: '同名门店',
      group: '乙工资组',
    });
    const ambiguous = {
      ...view,
      items: [...(view.items ?? []), ...(view.items ?? [])],
    };
    expect(resolveMemberReview(input, unnamed, ambiguous)).toBeUndefined();
  });
});

it('普通展示不以内部标识代替缺名资料', () => {
  expect(scopeName('门店（12）')).toBe('门店（12）');
  expect(scopeName('', '资料待核对')).toBe('资料待核对');
});

// 同一事项内即使稳定键正确，展示仍必须能区分同名候选。
it.each(['甲工资组', ''])('同名同组无法判断选中对象时阻断预览 %s', (group) => {
  const items = view.items?.map((item) => ({
    ...item,
    limit: ['a', 'b'],
    objects: item.objects?.map((object) => ({ ...object, group })),
  }));
  const candidate = { ...review, afterRows: [{ ...line, group }] };
  expect(
    resolveMemberReview(input, candidate, { ...view, items }),
  ).toBeUndefined();
});
