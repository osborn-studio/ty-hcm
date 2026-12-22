// 角色模板与成员授权分开，前端不能从完整权限或名称推断转授范围。
import { describe, expect, it } from 'vitest';

import {
  canPublish,
  draftRules,
  invalidRules,
  ruleChanges,
  templateChange,
  templateReady,
} from '../template';

const role = {
  id: 5,
  code: 'branch:lead',
  name: '店长',
  kind: 'CUSTOM',
  state: 'DRAFT',
  description: '本店',
  version: '1',
};
const until = new Date(Date.now() + 86_400_000).toISOString();
const rule = {
  bookId: '12',
  sourceVersion: '9007199254740994',
  itemId: 'schedule',
  objectIds: ['42', '43'],
  until,
};
const catalogs = [
  {
    bookId: rule.bookId,
    sourceVersion: rule.sourceVersion,
    items: [
      {
        id: 'schedule',
        name: '排班',
        // 生成客户端新增的五维字段，既有无字段和流程限制的模板保持原状。
        resource: 'schedule',
        action: 'view',
        fields: [],
        flow: undefined,
        node: undefined,
        states: ['STATELESS'],
        objects: [
          { id: '42', name: '门店一', kind: 'STORE', group: undefined },
          { id: '43', name: '门店二', kind: 'STORE', group: undefined },
        ],
      },
    ],
  },
];
const source = {
  role: { ...role, id: 6, state: 'ENABLED' },
  catalogs,
  revision: 'approved-source',
  defaultVersion: '2',
  current: [rule],
  copyable: [{ ...rule, objectIds: ['42'] }],
  defaults: [rule],
  history: [],
};
const target = {
  ...source,
  role,
  revision: 'empty-draft',
  defaultVersion: '',
  current: [],
  copyable: [],
  defaults: [],
};

describe('业务模板', () => {
  it('只有可维护的启用或草稿角色允许编辑，恢复依赖核准版本', () => {
    expect(canPublish('EDIT', target, true)).toBe(true);
    expect(canPublish('EDIT', source, false)).toBe(false);
    expect(canPublish('RESTORE', source, true)).toBe(true);
    expect(canPublish('RESTORE', target, true)).toBe(false);
    expect(
      canPublish(
        'EDIT',
        { ...source, role: { ...role, state: 'ARCHIVED' } },
        true,
      ),
    ).toBe(false);
  });

  it('复制只读取可转授子集，隔离两个草稿和源对象', () => {
    const rules = draftRules('COPY', target, source);
    expect(rules).toEqual(source.copyable);
    rules[0]?.objectIds?.push('43');
    expect(source.copyable[0]?.objectIds).toEqual(['42']);
    expect(draftRules('EDIT', target)).toEqual([]);
    expect(draftRules('RESTORE', source)).toEqual(source.defaults);
    expect(canPublish('COPY', target, true, source)).toBe(true);
    expect(canPublish('COPY', source, true, target)).toBe(false);
    expect(canPublish('COPY', target, true, target)).toBe(false);
  });

  it('拒绝跨目录、空对象、重复、已过期或超出可复制上限的范围', () => {
    expect(invalidRules(source, [rule])).toBe(false);
    for (const bad of [
      { bookId: '13' },
      { sourceVersion: 'old' },
      { objectIds: [] },
      { objectIds: ['99'] },
      { until: '2000-01-01T00:00:00Z' },
    ]) {
      expect(invalidRules(source, [{ ...rule, ...bad }])).toBe(true);
    }
    expect(invalidRules(source, [rule, rule])).toBe(true);
    expect(invalidRules(target, [rule], source.copyable)).toBe(true);
    expect(invalidRules(target, source.copyable, source.copyable)).toBe(false);
    expect(
      invalidRules(
        target,
        [
          {
            ...rule,
            objectIds: ['42'],
            until: new Date(Date.now() + 172_800_000).toISOString(),
          },
        ],
        source.copyable,
      ),
    ).toBe(true);
  });

  it('复制请求固定两边版本，不带成员和未选字段，恢复使用批准项', () => {
    const draft = draftRules('COPY', target, source);
    const request = templateChange(
      'COPY',
      target,
      { rules: draft, reason: '  仅本店  ' },
      source,
    );
    draft[0]?.objectIds?.push('43');
    expect(request).toMatchObject({
      action: 'COPY',
      roleId: 5,
      expectedVersion: '1',
      sourceId: 6,
      sourceRevision: source.revision,
      revision: target.revision,
      reason: '仅本店',
      rules: source.copyable,
    });
    expect(request.requestKey).toBeTruthy();
    expect(
      templateChange('RESTORE', source, { rules: [], reason: '恢复' }).rules,
    ).toEqual(source.defaults);
  });

  it('计算新增、修改及撤销范围，忽略对象排列顺序', () => {
    const extra = { ...rule, bookId: '13' };
    const changed = { ...rule, objectIds: ['42'] };
    expect(ruleChanges([rule], [{ ...rule, objectIds: ['43', '42'] }])).toEqual(
      [],
    );
    expect(
      ruleChanges([rule, extra], [changed, { ...rule, itemId: 'staff' }]).map(
        (r) => r.action,
      ),
    ).toEqual(['changed', 'removed', 'added']);
  });

  it('影响摘要必须包含全部计数和确认版本', () => {
    const impact = {
      members: '0',
      books: '1',
      ranges: '2',
      tasks: '3',
      rules: '4',
      guardVersion: '7',
    };
    expect(templateReady(impact)).toBe(true);
    expect(templateReady({ ...impact, ranges: '-1' })).toBe(false);
    expect(templateReady({ ...impact, books: undefined })).toBe(false);
  });
});
