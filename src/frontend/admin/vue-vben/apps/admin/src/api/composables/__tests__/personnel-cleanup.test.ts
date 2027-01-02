// 复用平台会话与请求失效入口，按页签范围清理。
import { effectScope } from 'vue';

import { expect, it, vi } from 'vitest';

import { clearPersonnel, isPersonnelTab } from '../../../stores/personnel';
import { releaseBookRequests } from '../../../transport/rest/request-api';
import { fetchPersonnel, usePersonnel } from '../../personnel';

// 用真实生成服务和虚构末端构造单例。
vi.mock('../../client', async () => {
  const { createApiClient } = await import(
    '../../generated/hcm/admin/service/v1'
  );
  return { hcmApiClient: createApiClient({ unary: vi.fn() } as never) };
});
vi.mock('../../../transport/rest/request-client', () => ({
  RequestClient: {},
}));
vi.mock('@vben/stores', () => ({ useAccessStore: vi.fn() }));

// 选账清理不能等到下一次页面挂载。
it('挂载期接收清场，组件外和组件内复用相同服务', () => {
  const scope = effectScope();
  const close = vi.fn();
  expect(scope.run(() => usePersonnel(close))).toBe(fetchPersonnel());
  releaseBookRequests();
  expect(close).toHaveBeenCalledOnce();
  scope.stop();
  clearPersonnel();
  expect(close).toHaveBeenCalledOnce();
});

// 无关菜单不能受影响。
it('只清理人事页签', () => {
  for (const page of [
    'personnel',
    'personnel/entry',
    'my-entry',
    'my-profile',
    'today',
    'workbench/mine',
    'workbench/pending',
    'workbench/handled',
    'roles/personnel-fields',
  ])
    expect(isPersonnelTab(`/app/${page}`)).toBe(true);
  for (const page of [
    'workbench',
    'roles',
    'books',
    'personnel-other',
    'my-profile-other',
  ])
    expect(isPersonnelTab(`/app/${page}`)).toBe(false);
});
