// 只替换当前会话与业务方法，验证实际单例适配。
import { expect, it, vi } from 'vitest';

import { personnelApi } from '../../personnel';

// 模拟已登录但尚未选账的访问状态。
const state = vi.hoisted(() => ({
  accessToken: 'synthetic',
  accessCodes: ['hcm:books:enabled', 'hcm:books:required'],
  isAccessChecked: true,
}));
const read = vi.hoisted(() => vi.fn().mockResolvedValue({ items: [] }));
vi.mock('@vben/stores', () => ({ useAccessStore: () => state }));
vi.mock('../../client', () => ({
  hcmApiClient: { enterprisePersonnel: { PersonnelCapabilities: read } },
}));

// 每个请求动态读取会话，不能缓存初态。
it('当前会话选账前、退出后不得发起能力读取', async () => {
  await expect(personnelApi.PersonnelCapabilities()).rejects.toMatchObject({
    code: 403,
  });
  state.accessCodes.pop();
  await personnelApi.PersonnelCapabilities();
  state.accessToken = '';
  await expect(personnelApi.PersonnelCapabilities()).rejects.toMatchObject({
    code: 403,
  });
  expect(read).toHaveBeenCalledTimes(1);
});
