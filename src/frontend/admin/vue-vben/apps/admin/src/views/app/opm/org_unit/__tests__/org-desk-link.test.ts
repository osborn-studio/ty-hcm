// 组织页提交后的单据链接：去哪一页只看后端下发的页面，没有去处就不给链接。
import type { Row } from '../../../directory/model';

import type { OrgTree } from '#/api/composables/enterprise-org';

import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import IntentDrawer from '../intent-drawer.vue';
import { intentLabels } from '../intent-labels';

const service = vi.hoisted(() => ({
  PreviewIntent: vi.fn(),
  users: vi.fn(),
  WorkflowChange: vi.fn(),
  WorkflowDesk: vi.fn(),
  WorkflowPreview: vi.fn(),
}));
const pages = vi.hoisted(() => ({ list: [] as any[] })); // 本人能进的页面
vi.mock('#/api/composables/directory', () => ({
  listDirectory: service.users,
}));
vi.mock('#/api/composables/enterprise-org', () => ({ enterpriseOrg: service }));
vi.mock('#/api/composables/enterprise-workflow', () => ({ workflow: service }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('vue-router', () => ({
  useRouter: () => ({
    getRoutes: () => pages.list,
    hasRoute: (name: string) => pages.list.some((row) => row.name === name),
  }),
}));

const row = {
  history: { pathName: '集团 / 南店' },
  id: 32,
  name: '南店',
  status: 'ON',
} as Row;
const tree = {
  day: '2026-01-20',
  guardVersion: '91',
  managed: true,
  today: '2026-01-20',
} as OrgTree;
const split = { children: [{}], name: 'WorkspaceHome' }; // 人事待办的工作台
const whole = { children: [], name: 'WorkspaceHome' }; // 原来的工作台

beforeEach(() => {
  vi.resetAllMocks();
  pages.list = [];
  service.users.mockResolvedValue({ items: [] });
  service.PreviewIntent.mockResolvedValue({
    review: { guardVersion: '91' },
    route: 'APPROVAL',
  });
  service.WorkflowDesk.mockResolvedValue({
    forms: [{ business: 'UPDATE', id: 'one', orgId: 32 }],
  });
  service.WorkflowPreview.mockResolvedValue({ proof: 'ok' });
  service.WorkflowChange.mockResolvedValue({
    caseId: '71',
    revision: '1',
    version: '2',
  });
});

/** 走到已经存好草稿的那一步。 */
async function drafted() {
  const view = mount(IntentDrawer, {
    global: {
      stubs: {
        ADrawer: { template: '<div><slot /></div>' },
        RouterLink: RouterLinkStub,
      },
    },
    props: { all: [row], kind: 'RENAME', leaders: true, row, tree },
  });
  await flushPromises();
  await view.get('[data-testid="intent-name"]').setValue('新名');
  await view.get('[data-testid="intent-reason"]').setValue('修改');
  await view.get('[data-testid="intent-preview"]').trigger('click');
  await flushPromises();
  expect(view.findComponent(RouterLinkStub).exists()).toBe(false);
  await view.get('[data-testid="intent-confirm"]').trigger('click');
  await flushPromises();
  return view;
}

it('两样都管的人直接打开组织待办里的那张单', async () => {
  pages.list = [split, { children: [], name: 'OrganizationDesk' }];
  const view = await drafted();
  expect(view.findComponent(RouterLinkStub).props('to')).toEqual({
    name: 'OrganizationDesk',
    query: { caseId: '71' },
  });
  view.unmount();
});

it('只管组织的人在工作台打开那张单', async () => {
  pages.list = [whole];
  const view = await drafted();
  expect(view.findComponent(RouterLinkStub).props('to')).toEqual({
    name: 'WorkspaceHome',
    query: { caseId: '71' },
  });
  view.unmount();
});

it('没有组织待办的人不给链接，不把人带到人事待办', async () => {
  pages.list = [split];
  const view = await drafted();
  expect(view.findComponent(RouterLinkStub).exists()).toBe(false);
  expect(view.text()).toContain('drafted');
  view.unmount();
});

it('中英文都说打开这张单，不再说去工作台', () => {
  expect(intentLabels['zh-CN'].go).toBe('打开这张组织变更单');
  expect(intentLabels['zh-CN'].info).not.toContain('工作台');
  expect(intentLabels['en-US'].go).toBe('Open this organization request');
  expect(intentLabels['en-US'].info).not.toContain('workbench');
});
