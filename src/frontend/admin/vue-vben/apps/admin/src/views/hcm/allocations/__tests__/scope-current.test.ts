// 现有授权逐条写清能做什么、能看谁、到什么时候；取消勾选时列出会收回什么。
import type { HcmAllocationView } from '#/api';

import { mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import { currentGrants, removedChoices } from '../scope-current';
import ScopeCurrent from '../scope-current.vue';
import { editScope } from '../scope-form';

// 带参数的词条把参数接在键名后面，方便核对填进去的内容。
vi.mock('@vben/locales', () => ({
  $t: (key: string, params: Record<string, unknown> = {}) =>
    [key, ...Object.values(params)].join(' '),
}));

// 虚构的两项授权，第二项没有给出范围。
const view = {
  assigned: true,
  from: '2026-10-05T01:00:00Z',
  guardVersion: '1',
  items: [
    {
      dateFrom: '2026-10-01',
      dateTo: '2027-03-31',
      id: 'schedule',
      limit: ['s1', 's2', 's3'],
      name: '查看排班',
      objects: [
        { id: 's1', name: '一店' },
        { id: 's2', name: '二店' },
        { id: 's3', name: '三店' },
      ],
      selected: ['s1', 's2'],
      until: '2027-12-31T15:59:59Z',
      usable: true,
    },
    {
      id: 'entry',
      limit: [],
      name: '办理入职',
      objects: [{ id: 's1', name: '一店' }],
      selected: [],
      until: '2027-12-31T15:59:59Z',
      usable: true,
    },
  ],
  roleId: 3,
  roleName: 'HR 专员',
  sourceVersion: 'v1',
  until: '2027-06-30T15:59:59Z',
  userId: 21,
} as unknown as HcmAllocationView;

describe('现有授权', () => {
  it('成员授权只列已给出的事项，写清范围、期限和来源', () => {
    const grants = currentGrants(view);
    expect(grants).toHaveLength(1);
    expect(grants[0]).toMatchObject({
      can: '查看排班',
      key: 'schedule',
      source: 'HR 专员',
    });
    expect(grants[0]?.who).toBe('一店、二店');
    expect(grants[0]?.days).toContain('2026-10-01');
    expect(grants[0]?.days).toContain('2027-03-31');
    expect(grants[0]?.from).toContain('2026-10-0');
    expect(grants[0]?.until).toContain('2027-0');
  });

  it('角色上限只列正在改的那一项，按上限写范围和期限', () => {
    const grants = currentGrants({ ...view, userId: 0 }, 0);
    expect(grants.map((grant) => grant.who)).toEqual(['一店、二店、三店']);
    expect(grants[0]?.from).toBeUndefined();
    expect(grants[0]?.days).toBeUndefined();
    expect(grants[0]?.until).toMatch(/^202[78]-\d\d-\d\d /);
    expect(currentGrants({ ...view, userId: 0 }, 1)).toEqual([]);
  });

  it('每条授权用清单列出三件事', () => {
    const wrapper = mount(ScopeCurrent, {
      props: { grants: currentGrants(view), label: '现在的授权' },
    });
    expect(wrapper.get('ul').attributes('aria-label')).toBe('现在的授权');
    const names = wrapper.findAll('li dt').map((item) => item.text());
    expect(names.slice(0, 2)).toEqual([
      'osAccess.grant.can',
      'osAccess.grant.who',
    ]);
    expect(names).toContain('osAccess.grant.until');
    expect(names).toContain('osAccess.grant.source');
  });
});

describe('会收回的范围', () => {
  it('没有取消勾选时不提示', () => {
    expect(removedChoices(view, editScope(view))).toEqual([]);
  });

  it('取消勾选后写明哪一项少了什么', () => {
    const draft = editScope(view);
    if (draft.groups[0]) draft.groups[0].ids = ['s1'];
    expect(removedChoices(view, draft)).toEqual([
      { can: '查看排班', key: 'schedule', who: '二店' },
    ]);
  });

  it('改上限时只比较正在改的那一项', () => {
    const limit = { ...view, userId: 0 };
    const draft = editScope(limit, 1);
    if (draft.groups[0]) draft.groups[0].ids = [];
    expect(removedChoices(limit, draft)).toEqual([]);
    draft.index = 0;
    expect(removedChoices(limit, draft)[0]?.who).toBe('一店、二店、三店');
  });
});
