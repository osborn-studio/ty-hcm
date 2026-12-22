// 不允许下一次登录继承退出用户的身份、租户及角色。
import { createPinia, setActivePinia } from 'pinia';
import { expect, it } from 'vitest';

import { useUserStore } from '../user';

/** 使用实际用户状态验证退出清理。 */
it('退出后清空用户信息和角色', () => {
  setActivePinia(createPinia());
  const store = useUserStore();
  store.setUserInfo({
    avatar: '',
    id: 1,
    nickname: '',
    realname: '',
    roles: ['hcm.role.manage'],
    tenantId: 1,
    username: '',
  });

  store.$reset();

  expect(store.userInfo).toBeNull();
  expect(store.userRoles).toEqual([]);
  expect(store.tenantId).toBeNull();
});
