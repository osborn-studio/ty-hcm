// 使用真实 Vue 视图与内存会话，禁止注册测试路由。
import { createApp, reactive } from 'vue';

import { expect, it, vi } from 'vitest';

import Page from '../index.vue';
import { required } from './required';

// 只模拟平台对页面的依赖。
const api = vi.hoisted(() => ({
  PersonnelCapabilities: vi.fn(),
  PersonnelRoster: vi.fn(),
}));
const router = vi.hoisted(() => ({ replace: vi.fn(), push: vi.fn() }));
vi.mock('vue-router', () => ({ useRouter: () => router }));
vi.mock('../../../../api/personnel', () => ({ personnelApi: api }));

// 失权时工作台菜单不受影响。
const desk = { path: '/app/workbench' };
const routes = [
  desk,
  { path: '/app/personnel' },
  { path: '/app/personnel/detail/:ref', meta: { hideInMenu: true } },
];
const access = reactive({
  accessToken: 'synthetic',
  isAccessChecked: true,
  accessCodes: ['hcm:books:enabled'],
  accessRoutes: [desk],
  accessMenus: [desk],
  setAccessRoutes: vi.fn(),
  setAccessMenus: vi.fn(),
});

vi.mock('@vben/stores', () => ({ useAccessStore: () => access }));

// 不可依靠手动地址激活业务页面。
it('无人员路由时拒绝直达，隐藏查询表单', () => {
  const root = document.createElement('div');
  const app = createApp(Page);
  app.mount(root);
  expect(root.querySelector('form')).toBeNull();
  expect(api.PersonnelCapabilities).not.toHaveBeenCalled();
  app.unmount();
});

// 失败先移除失效入口。
it('连续两次返回残缺授权，仅移除人员菜单和人员路由', async () => {
  Object.assign(access, {
    accessRoutes: routes,
    accessMenus: routes.slice(0, 2),
  });
  api.PersonnelCapabilities.mockResolvedValue({
    items: [{ action: 'roster', objectId: 'A' }],
  });
  const app = createApp(Page);
  const root = document.createElement('div');
  app.mount(root);
  const date = required(root.querySelector<HTMLInputElement>('[name=date]'));
  date.value = '2026-12-23';
  date.dispatchEvent(new Event('input'));
  required(root.querySelector('form')).dispatchEvent(new Event('submit'));
  await vi.waitFor(() =>
    expect(access.setAccessMenus).toHaveBeenCalledWith([desk]),
  );
  expect(access.setAccessRoutes).toHaveBeenCalledWith([desk]);
  expect(api.PersonnelRoster).not.toHaveBeenCalled();
  app.unmount();
});

// 只为此组用例配置合成的原登录与获权查询。
function prepareScope() {
  Object.assign(access, {
    accessToken: 'synthetic-a',
    isAccessChecked: true,
    accessRoutes: routes,
    accessMenus: routes.slice(0, 2),
  });
  api.PersonnelCapabilities.mockResolvedValue({
    items: [{ action: 'roster', objectId: 'A', until: '2099-01-01T00:00:00Z' }],
  });
  api.PersonnelRoster.mockResolvedValue({
    items: [{ key: 'K', staffNo: '0007' }],
    snapshot: 'old',
    total: 21,
  });
}

// 真实挂载名单，从工号查询翻至第二页，点击后模拟列表被路由卸载。
async function leaveList() {
  prepareScope();
  const root = document.createElement('div');
  const app = createApp(Page);
  app.mount(root);
  await selectSecondPage(root);
  required(root.querySelector<HTMLButtonElement>('[data-detail]')).click();
  app.unmount();
  return String(router.push.mock.calls.at(-1)?.[0]).split('/').at(-1) ?? '';
}

// 通过页面事件保存真实分页条件。
async function selectSecondPage(root: HTMLElement) {
  for (const [name, value] of Object.entries({
    date: '2026-12-23',
    staffNo: '0007',
  })) {
    const field = required(
      root.querySelector<HTMLInputElement>(`[name=${name}]`),
    );
    field.value = value;
    field.dispatchEvent(new Event('input'));
  }
  required(root.querySelector('form')).dispatchEvent(new Event('submit'));
  await vi.waitFor(() =>
    expect(root.querySelector('[data-next]')).toBeTruthy(),
  );
  required(root.querySelector<HTMLButtonElement>('[data-next]')).click();
  await vi.waitFor(() => expect(root.textContent).toContain('第 2 / 2 页'));
}

// 同一事件循环内退出并恢复等权的新登录，不在失权期间访问上下文。
function changeAccount() {
  access.accessToken = '';
  access.isAccessChecked = false;
  access.accessRoutes = [];
  access.accessToken = 'synthetic-b';
  access.accessRoutes = routes;
  access.isAccessChecked = true;
}

// 旧详情与返回动作都必须失效，正常续期保留定位。
it('列表卸载后同窗换人，不需中途读取即可清除详情和返回条件', async () => {
  const { resolveTarget, backToRoster, takeReturn } = await import(
    '../roster-context'
  );
  const ref = await leaveList();
  access.accessToken = 'synthetic-renewal';
  expect(resolveTarget(ref)?.query).toMatchObject({
    page: 2,
    staffNo: '0007',
    snapshot: 'old',
  });
  router.push.mockClear();
  changeAccount();
  expect(resolveTarget(ref)).toBeUndefined();
  backToRoster();
  expect(router.push).not.toHaveBeenCalled();
  expect(takeReturn()).toBeUndefined();
});

// 用户直接回到名册时也不能把旧条件发送给后端。
it('不经详情解析直接重挂列表，新账号不发旧查询', async () => {
  await leaveList();
  api.PersonnelRoster.mockClear();
  api.PersonnelCapabilities.mockClear();
  changeAccount();
  const app = createApp(Page);
  const root = document.createElement('div');
  app.mount(root);
  await vi.dynamicImportSettled();
  expect(api.PersonnelCapabilities).not.toHaveBeenCalled();
  expect(api.PersonnelRoster).not.toHaveBeenCalled();
  expect(
    required(root.querySelector<HTMLInputElement>('[name=staffNo]')).value,
  ).toBe('');
  app.unmount();
});

// 同一账号正常返回仍应回读原来的第二页，仅发一次名册读取。
it('同会话续期后正常返回保留第二页筛选并只回读一次', async () => {
  const { backToRoster, resolveTarget } = await import('../roster-context');
  const ref = await leaveList();
  access.accessToken = 'renewed-same-session';
  api.PersonnelRoster.mockClear();
  backToRoster();
  expect(router.push).toHaveBeenLastCalledWith('/app/personnel');
  const app = createApp(Page);
  const root = document.createElement('div');
  app.mount(root);
  await vi.waitFor(() => expect(root.textContent).toContain('第 2 / 2 页'));
  expect(api.PersonnelRoster).toHaveBeenCalledOnce();
  expect(api.PersonnelRoster).toHaveBeenCalledWith(
    expect.objectContaining({ staffNo: '0007', page: 2, snapshot: 'old' }),
  );
  expect(resolveTarget(ref)).toBeUndefined();
  app.unmount();
});
