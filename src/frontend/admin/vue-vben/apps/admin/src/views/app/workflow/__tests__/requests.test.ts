// 原 CREATE、MOVE 草稿保持既有字段，同时满足生成 WorkForm 的完整结构。
import type { WorkChoice } from '#/api/composables/enterprise-workflow';

import { expect, it } from 'vitest';

import { differences, draft } from '../requests';
import { orgApproval, workForm } from './fixtures';

const choice: WorkChoice = {
  brand: 'pine',
  business: 'CREATE',
  code: 'STORE-01',
  id: 'scope-1',
  kind: 'STORE',
  name: '滨江店',
  orgId: 31,
};

// 原草稿只新增显式缺省字段，不改变任何组织输入的既有含义。
it.each([
  {
    business: 'CREATE',
    organization: {
      action: 'CREATE',
      approvalId: undefined,
      mergeId: undefined,
      leaderId: undefined,
      orgId: undefined,
      parentId: 31,
      name: '',
      code: '',
      kind: 'DEPARTMENT',
      brand: 'pine',
      effectiveOn: '',
      reason: '',
    },
  },
  {
    business: 'MOVE',
    organization: {
      action: 'MOVE',
      approvalId: undefined,
      mergeId: undefined,
      leaderId: undefined,
      orgId: 31,
      parentId: undefined,
      name: '滨江店',
      code: 'STORE-01',
      kind: 'STORE',
      brand: '',
      effectiveOn: '',
      reason: '',
    },
  },
])('$business 草稿保留原行为并补齐生成字段', ({ business, organization }) => {
  expect(draft({ ...choice, business })).toEqual({
    business,
    objectId: 'scope-1',
    evidenceId: '',
    fields: undefined,
    guardVersion: undefined,
    clearLeader: undefined,
    organization,
  });
});

// 序列化前的表单对象必须实际带有生成契约定义的缺省字段。
it.each(['CREATE', 'MOVE'])('%s 草稿显式包含局部变更保护字段', (business) => {
  const result = draft({ ...choice, business });
  for (const key of ['clearLeader', 'fields', 'guardVersion']) {
    expect(Object.hasOwn(result, key), key).toBe(true);
    expect(result[key as keyof typeof result]).toBeUndefined();
  }
});

// 修订对照必须覆盖负责人调整和合并承接组织。
it('修订差异包含负责人和合并承接组织', () => {
  const before = workForm({
    business: 'UPDATE',
    organization: orgApproval({ name: '滨江店', leaderId: 88 }),
  });
  const renamed = workForm({
    business: 'UPDATE',
    clearLeader: true,
    organization: orgApproval({ name: '滨江旗舰店', leaderId: 0 }),
  });
  expect(differences(before, renamed)).toContainEqual({
    key: 'leader',
    before: '88',
    after: '',
  });
  expect(
    differences(
      before,
      workForm({
        business: 'MERGE',
        organization: orgApproval({
          name: '滨江店',
          leaderId: 88,
          mergeId: 32,
        }),
      }),
    ),
  ).toContainEqual({ key: 'merge', before: '', after: '32' });
});
