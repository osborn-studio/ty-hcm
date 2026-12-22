// 既有核准动作不可借普通目录读权办理。
import { describe, expect, it } from 'vitest';

import { businessEntry, suitableRole } from '../business';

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
