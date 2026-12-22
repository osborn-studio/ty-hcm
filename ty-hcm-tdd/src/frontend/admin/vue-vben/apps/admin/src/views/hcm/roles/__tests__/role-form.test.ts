// 只验证界面可执行的操作和字段约束，最终结果由服务器裁定。
import { describe, expect, it } from 'vitest';

import {
  availableActions,
  checkForm,
  cleanFields,
  validImpact,
} from '../role-form';

const fields = { name: '招聘专员', description: '受理招聘需求', reason: '' };
const impact = {
  guardVersion: '9007199254740993',
  members: '0',
  rules: '0',
  tasks: '0',
};

describe('角色操作', () => {
  // 任何未知类型或状态按只读处理。
  it('预设角色、归档角色和无管理权限均无编辑入口', () => {
    expect(availableActions('PRESET', 'ENABLED', true)).toEqual([]);
    expect(availableActions('CUSTOM', 'ARCHIVED', true)).toEqual([]);
    expect(availableActions('CUSTOM', 'DRAFT', false)).toEqual([]);
    expect(availableActions('CUSTOM', '', true)).toEqual([]);
  });

  // 不为草稿或启用中的角色提供直接归档。
  it('自定义角色只开放当前状态允许的操作', () => {
    expect(availableActions('CUSTOM', 'DRAFT', true)).toEqual([
      'EDIT',
      'ENABLE',
    ]);
    expect(availableActions('CUSTOM', 'ENABLED', true)).toEqual([
      'EDIT',
      'DISABLE',
    ]);
    expect(availableActions('CUSTOM', 'DISABLED', true)).toEqual([
      'EDIT',
      'ENABLE',
      'ARCHIVE',
    ]);
  });
});

describe('表单校验', () => {
  // ASCII 及全角空格清除后仍必须有名称与职责。
  it('规范空白后拒绝缺少名称或职责的预览', () => {
    expect(cleanFields({ ...fields, name: '　招聘专员 ' })).toEqual(fields);
    expect(checkForm('CREATE', { ...fields, name: ' ' })).toBe('name');
    expect(checkForm('EDIT', { ...fields, description: '　' })).toBe(
      'description',
    );
  });

  // 以字符为单位，与服务端字符计数一致。
  it('正确处理字符边界，不能按 UTF-16 长度截断', () => {
    expect(
      checkForm('CREATE', { ...fields, name: '𠮷'.repeat(64) }),
    ).toBeUndefined();
    expect(checkForm('CREATE', { ...fields, name: '𠮷'.repeat(65) })).toBe(
      'name',
    );
    expect(
      checkForm('EDIT', { ...fields, description: '岗'.repeat(501) }),
    ).toBe('description');
  });

  // 停用和归档需明确操作原因。
  it('仅停用、归档强制填写原因，所有操作限制原因长度', () => {
    expect(checkForm('DISABLE', fields)).toBe('reason');
    expect(checkForm('ARCHIVE', fields)).toBe('reason');
    expect(checkForm('ENABLE', fields)).toBeUndefined();
    expect(checkForm('CREATE', { ...fields, reason: '理'.repeat(501) })).toBe(
      'reason',
    );
  });

  // 拒绝残缺预览和仍有引用的归档，保留超大整数字符串。
  it('缺少影响数据或有效版本不能确认，归档需要零引用', () => {
    expect(validImpact('CREATE', impact)).toBe(true);
    expect(validImpact('EDIT', { ...impact, guardVersion: '' })).toBe(false);
    expect(validImpact('EDIT', { ...impact, rules: undefined })).toBe(false);
    expect(
      validImpact('DISABLE', { ...impact, tasks: '9007199254740993' }),
    ).toBe(true);
    expect(validImpact('ARCHIVE', { ...impact, members: '1' })).toBe(false);
  });
});
