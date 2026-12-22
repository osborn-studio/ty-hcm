// 校验切换会话不会保留旧菜单、权限码或访问时间。
import { expect, it, vi } from 'vitest';

import { bookTransition } from '../book-session';

// 令牌仅在测试进程中随机生成，不记录内容。
function reply() {
  return {
    access_token: crypto.randomUUID(),
    refresh_token: crypto.randomUUID(),
    expires_in: '1800',
    refresh_expires_in: '3600',
  };
}

// 先清空旧查询、订阅和草稿，再写入新会话并重新进入工作台。
it('会话切换按顺序清理旧状态、替换令牌和重入', () => {
  const clear = vi.fn();
  const install = vi.fn();
  const reload = vi.fn();
  const data = reply();
  bookTransition(data, { clear, install, reload }, 100);
  expect(clear.mock.invocationCallOrder[0]).toBeLessThan(
    install.mock.invocationCallOrder[0] ?? 0,
  );
  expect(install.mock.invocationCallOrder[0]).toBeLessThan(
    // 检查毫秒有效期及两个令牌。
    reload.mock.invocationCallOrder[0] ?? 0,
  );
  expect(install.mock.calls[0]?.[0]).toMatchObject({
    accessToken: data.access_token,
    refreshToken: data.refresh_token,
    accessTokenExpireTime: 1_800_100,
    refreshTokenExpireTime: 3_600_100,
  });
});

// 切换回执不完整时不产生半更新的登录态。
it('缺失令牌或有效期时拒绝覆盖', () => {
  const effects = { clear: vi.fn(), install: vi.fn(), reload: vi.fn() };
  for (const patch of [
    { access_token: '' },
    { refresh_token: '' },
    { expires_in: '0' },
    { refresh_expires_in: 'NaN' },
  ]) {
    expect(() => bookTransition({ ...reply(), ...patch }, effects)).toThrow();
  }
  expect(effects.install).not.toHaveBeenCalled();
  expect(effects.reload).not.toHaveBeenCalled();
});
