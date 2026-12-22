// 0006 复用通用目录的稳定编号，并分别使用两种服务端版本。
import { describe, expect, it } from 'vitest';

import {
  canEditTree,
  definitionChange,
  definitionError,
  definitionPage,
  enabledDefinitions,
  lifecycle,
  treeChange,
  verifiedImpact,
} from '../definitions';

const custom = {
  id: 18,
  kind: 'CUSTOM',
  name: '店长',
  code: 'branch:lead',
  state: 'DRAFT',
  description: '负责本店排班',
  version: '1',
};
const preset = {
  ...custom,
  id: 8,
  kind: 'PRESET',
  name: 'HR 专员',
  code: 'hcm:hr',
  state: 'ENABLED',
};
const values = {
  name: ' 店长 ',
  code: ' branch:lead ',
  description: ' 排班与复核 ',
  reason: ' 业务调整 ',
};
const open = ['directory:role:read', 'hcm:books:enabled', 'hcm:role:read'];

describe('企业角色生命周期', () => {
  it('账套通用权限树只更新授权项，保留草稿和停用状态，不允许改身份或新建', () => {
    const row = {
      id: 18,
      code: custom.code,
      name: custom.name,
      version: '905',
      permissionIds: [8],
    };
    expect(canEditTree(undefined)).toBe(false);
    expect(canEditTree({ ...row, protected: true })).toBe(false);
    expect(
      canEditTree({ ...row, definition: { ...custom, state: 'ARCHIVED' } }),
    ).toBe(false);
    for (const state of ['DRAFT', 'ENABLED', 'DISABLED']) {
      expect(canEditTree({ ...row, definition: { ...custom, state } })).toBe(
        true,
      );
    }
    expect(canEditTree(row)).toBe(true);
    expect(
      treeChange(
        row,
        { name: '非法改名', code: 'illegal', permissionIds: [7] },
        'key',
      ),
    ).toEqual({
      id: 18,
      expectedVersion: '905',
      data: { permissionIds: [7] },
      updateMask: ['permissionIds'],
      requestKey: 'key',
    });
    expect(treeChange(row, { ...row, status: 'ON' }, 'key')).toBeUndefined();
  });

  it('等待选账时不允许旧账套查询', () => {
    expect(enabledDefinitions([...open, 'hcm:books:required'])).toBe(false);
  });

  it('仅在目录、账套和业务角色准入同时满足时开启', () => {
    expect(enabledDefinitions(open)).toBe(true);
    for (const code of open) {
      expect(enabledDefinitions(open.filter((value) => value !== code))).toBe(
        false,
      );
    }
  });

  it('跨页筛选来源、状态和编码，以编号关联成员并保留各自版本', () => {
    const rows = [
      { id: 18, code: custom.code, version: '763', memberIds: [14] },
    ];
    const list = [preset, custom, { ...custom, id: 19, state: 'DISABLED' }];
    const filter = {
      keyword: ' LEAD ',
      kind: 'CUSTOM',
      state: 'DRAFT',
      page: 1,
      size: 1,
    };
    const page = definitionPage(list, rows, filter);
    expect(page.total).toBe('1');
    expect(page.items[0]).toMatchObject({
      version: '763',
      memberIds: [14],
      definition: custom,
    });
    expect(
      definitionPage(list, rows, {
        ...filter,
        keyword: '',
        kind: '',
        state: '',
        page: 2,
      }).items[0]?.id,
    ).toBe(18);
  });

  it('不推断预设身份，只允许维护自定义、未归档且授权有效的角色', () => {
    expect(lifecycle(preset, true)).toEqual([]);
    expect(lifecycle(custom, false)).toEqual([]);
    expect(lifecycle({ ...custom, state: 'ARCHIVED' }, true)).toEqual([]);
    expect(lifecycle({ ...custom, state: 'ENABLED' }, true)).toEqual([
      'EDIT',
      'DISABLE',
    ]);
    expect(lifecycle({ ...custom, state: 'DISABLED' }, true)).toEqual([
      'EDIT',
      'ENABLE',
      'ARCHIVE',
    ]);
    expect(lifecycle(custom, true)).toEqual(['EDIT', 'ENABLE', 'DELETE']);
    expect(lifecycle({ ...custom, version: '2' }, true)).toEqual([
      'EDIT',
      'ENABLE',
    ]);
  });

  it('新增编码经校验，编辑及启停绝不覆盖编码，删除需要原因', () => {
    expect(definitionError('CREATE', { ...values, code: 'HCM:lead' })).toBe(
      'code',
    );
    expect(definitionError('CREATE', { ...values, code: 'aa bb' })).toBe(
      'code',
    );
    expect(definitionError('CREATE', values)).toBeUndefined();
    expect(definitionError('DELETE', { ...values, reason: '  ' })).toBe(
      'reason',
    );
    expect(definitionChange('CREATE', values)).toMatchObject({
      id: 0,
      expectedVersion: '0',
      name: '店长',
      code: 'branch:lead',
      description: '排班与复核',
    });
    const edit = definitionChange('EDIT', values, {
      ...custom,
      version: '9007199254740993',
    });
    expect(edit.code).toBeUndefined();
    expect(edit.expectedVersion).toBe('9007199254740993');
    expect(definitionChange('DELETE', values, custom).name).toBeUndefined();
  });

  it('预览数字不全、版本缺失或删除仍有引用时不开放确认', () => {
    const impact = { guardVersion: '1', members: '0', rules: '0', tasks: '0' };
    expect(verifiedImpact('DELETE', impact)).toBe(true);
    expect(verifiedImpact('DELETE', { ...impact, members: '1' })).toBe(false);
    expect(verifiedImpact('DISABLE', { ...impact, members: '1' })).toBe(true);
    expect(verifiedImpact('ENABLE', { ...impact, guardVersion: '' })).toBe(
      false,
    );
    expect(verifiedImpact('EDIT', { ...impact, tasks: undefined })).toBe(false);
  });
});
