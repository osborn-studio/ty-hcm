// 既有核准动作不可借普通目录读权办理。
import { describe, expect, it } from 'vitest';

import {
  businessEntry,
  directoryConflict,
  directoryConflictKey,
  saveFailure,
  suitableRole,
} from '../business';

describe('整合版管理入口', () => {
  const mode = 'hcm:directory:workspace';
  it('原版或仅目录写入者看不到业务操作', () => {
    expect(businessEntry('user', ['hcm:account:manage'])).toBe(false);
    expect(businessEntry('role', [mode, 'directory:role:write'])).toBe(false);
    expect(businessEntry('org', [mode, 'hcm:account:manage'])).toBe(false);
  });
  it('账号和角色管理独立，管理员身份不能用作业务角色', () => {
    expect(businessEntry('user', [mode, 'hcm:account:manage'])).toBe(true);
    expect(businessEntry('role', [mode, 'hcm:account:manage'])).toBe(false);
    expect(
      suitableRole({ id: 2, code: 'platform:admin', status: 'ON' }),
    ).toBeUndefined();
    expect(
      suitableRole({ id: 5, code: 'supervisor', status: 'OFF' }),
    ).toBeUndefined();
    expect(
      suitableRole({ id: 5, code: 'supervisor', status: 'ON' }),
    ).toMatchObject({ id: 5, code: 'supervisor', state: 'ENABLED' });
  });
});

// 仅岗位停用的人事占用原因需要引导核单，其余冲突保留原来提示。
it('p73 岗位停用按指定原因提醒先核对人事单据', () => {
  const blocked = {
    code: 409,
    reason: 'DIRECTORY_PERSONNEL_IN_USE',
    message: 'internal',
  };
  expect(directoryConflictKey('position', blocked)).toBe('personnelInUse');
  expect(directoryConflictKey('role', blocked)).toBe('conflict');
  expect(
    directoryConflictKey('position', { code: 409, reason: 'VERSION_CONFLICT' }),
  ).toBe('conflict');
  expect(directoryConflictKey('position', undefined)).toBe('conflict');
});

// 已获权的岗位冲突摘要不被通用提示覆盖，其他 409 不显示内部说明。
it('按授权显示岗位受影响的单据类型和日期', () => {
  const message = '待到岗入职第 1 笔，2026-12-30';
  const blocked = { code: 409, reason: 'DIRECTORY_PERSONNEL_IN_USE', message };
  const label = (key: string) => key;
  expect(directoryConflict('position', blocked, label)).toBe(message);
  expect(directoryConflict('user', blocked, label)).toBe('conflict');
  expect(
    directoryConflict('position', { ...blocked, reason: 'DUPLICATE' }, label),
  ).toBe('conflict');
  expect(
    directoryConflict('position', { ...blocked, message: '  ' }, label),
  ).toBe('personnelInUse');
});

// 校验不通过要告诉人哪里不对，服务器出错时不把内部说明给人看。
it('保存失败时只展示给人看的说明', () => {
  const label = (key: string) => key;
  const wrong = { code: 400, message: '编码已停用' };
  expect(saveFailure('org', wrong, label)).toBe('编码已停用');
  for (const code of [500, 503])
    expect(saveFailure('org', { code, message: 'internal' }, label)).toBe(
      'error',
    );
  expect(saveFailure('org', { code: 409, message: 'x' }, label)).toBe(
    'conflict',
  );
  expect(saveFailure('org', undefined, label)).toBe('error');
});
