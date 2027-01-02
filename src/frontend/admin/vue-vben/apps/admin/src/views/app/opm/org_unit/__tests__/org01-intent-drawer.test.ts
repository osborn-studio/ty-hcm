import type { Row } from '../../../directory/model';

// 设置负责人保留原预览链，关闭、取消和确认层均不得产生业务写入。
import type { OrgSnapshot, OrgTree } from '#/api/composables/enterprise-org';

import { flushPromises, mount } from '@vue/test-utils';
import { Drawer, Select } from 'ant-design-vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import IntentDrawer from '../intent-drawer.vue';

const service = vi.hoisted(() => ({
  ApplyIntent: vi.fn(),
  PreviewIntent: vi.fn(),
  users: vi.fn(),
  WorkflowChange: vi.fn(),
  WorkflowDesk: vi.fn(),
  WorkflowPreview: vi.fn(),
}));
vi.mock('#/api/composables/directory', () => ({
  listDirectory: service.users,
}));
vi.mock('#/api/composables/enterprise-org', () => ({ enterpriseOrg: service }));
vi.mock('#/api/composables/enterprise-workflow', () => ({ workflow: service }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

const row: Row = {
  id: 32,
  name: '南店',
  status: 'ON',
  leaderId: 7,
  leaderName: '原负责人',
  history: { pathName: '集团 / 南店' } as OrgSnapshot,
};
const tree: OrgTree = {
  managed: true,
  day: '2026-01-20',
  today: '2026-01-20',
  guardVersion: '91',
} as OrgTree;

// 挂载真实负责人表单，仅隔离 Drawer 的传送容器。
function drawer(kind: 'CREATE' | 'DISABLE' | 'LEADER' | 'RENAME' = 'LEADER') {
  return mount(IntentDrawer, {
    attachTo: document.body,
    props: { all: [row], kind, leaders: true, row, tree },
    global: {
      stubs: { RouterLink: true, ADrawer: { template: '<div><slot /></div>' } },
    },
  });
}

// 选择候选并填写事由，形成与打开初值不同的草稿。
async function editDraft(view: ReturnType<typeof drawer>) {
  view.getComponent(Select).vm.$emit('update:value', 9);
  await view.get('[data-testid="intent-reason"]').setValue('调整负责人');
}

describe('01-04 设置负责人草稿', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    service.users.mockResolvedValue({
      items: [{ id: 9, realname: '新任负责人', status: 'NORMAL' }],
    });
  });

  it('有稿取消先确认，Esc 继续保留，明确放弃才关闭且零写', async () => {
    const view = drawer();
    await flushPromises();
    await editDraft(view);
    await view.get('[data-testid="intent-cancel"]').trigger('click');
    expect(view.find('[data-testid="drawer-discard"]').exists()).toBe(true);
    expect(view.emitted('close')).toBeUndefined();
    await view.get('[data-testid="drawer-discard"]').trigger('keydown', {
      key: 'Escape',
    });
    expect(view.find('[data-testid="drawer-discard"]').exists()).toBe(false);
    expect(
      view.get<HTMLTextAreaElement>('[data-testid="intent-reason"]').element
        .value,
    ).toBe('调整负责人');
    await view.get('[data-testid="intent-cancel"]').trigger('click');
    await view.get('[data-testid="drawer-discard-confirm"]').trigger('click');
    expect(view.emitted('close')).toHaveLength(1);
    expect(service.PreviewIntent).not.toHaveBeenCalled();
    expect(service.ApplyIntent).not.toHaveBeenCalled();
    expect(service.WorkflowChange).not.toHaveBeenCalled();
    view.unmount();
  });

  it('dIRECT 双击只调用一次原 apply，不增加流程写或角色', async () => {
    service.PreviewIntent.mockResolvedValue({
      route: 'DIRECT',
      review: { guardVersion: '91', after: '集团 / 南店' },
    });
    service.ApplyIntent.mockResolvedValue({ id: 32, version: '3' });
    const view = drawer();
    await flushPromises();
    await editDraft(view);
    await view.get('[data-testid="intent-preview"]').trigger('click');
    await flushPromises();
    const confirm = view.get('[data-testid="intent-confirm"]');
    await Promise.all([confirm.trigger('click'), confirm.trigger('click')]);
    await flushPromises();
    expect(service.ApplyIntent).toHaveBeenCalledTimes(1);
    expect(service.WorkflowChange).not.toHaveBeenCalled();
    expect(view.emitted('saved')).toHaveLength(1);
    view.unmount();
  });

  it('未改直接关闭，预览提交中禁止误关', async () => {
    let complete!: (value: unknown) => void;
    service.PreviewIntent.mockImplementation(
      () =>
        new Promise((resolve) => {
          complete = resolve;
        }),
    );
    const view = drawer();
    await flushPromises();
    await view.get('[data-testid="intent-cancel"]').trigger('click');
    expect(view.emitted('close')).toHaveLength(1);
    await editDraft(view);
    await view.get('[data-testid="intent-preview"]').trigger('click');
    await view.get('[data-testid="intent-cancel"]').trigger('click');
    expect(view.emitted('close')).toHaveLength(1);
    expect(view.find('[data-testid="drawer-discard"]').exists()).toBe(false);
    complete({
      route: 'DIRECT',
      review: { guardVersion: '91', after: '集团 / 南店' },
    });
    await flushPromises();
    expect(service.ApplyIntent).not.toHaveBeenCalled();
    view.unmount();
  });
});

beforeEach(() => vi.clearAllMocks());
// 真实下拉不伪造更新事件，按实际可见性回调验收。
it.each(['LEADER', 'CREATE'] as const)('%s 展开、Esc 与焦点', async (kind) => {
  service.users.mockResolvedValue({
    items: [{ id: 9, realname: '候选人员', status: 'NORMAL' }],
  });
  const view = drawer(kind);
  await flushPromises();
  const input = view.get('[data-testid="intent-leader"] input');
  await input.trigger('mousedown');
  await flushPromises();
  expect(input.attributes('aria-expanded')).toBe('true');
  await input.trigger('keydown', { key: 'Escape', keyCode: 27 });
  expect(input.attributes('aria-expanded')).toBe('false');
  expect(document.activeElement).toBe(input.element);
  expect(view.emitted('close')).toBeUndefined();
  view.unmount();
});

// 预览和原审批采用同一份测试依据。
async function previewDraft(kind: 'LEADER' | 'RENAME', route = 'DIRECT') {
  service.PreviewIntent.mockResolvedValue({
    route,
    review: { guardVersion: '91' },
  });
  service.WorkflowDesk.mockResolvedValue({
    forms: [{ id: 'one', orgId: 32, business: 'UPDATE' }],
  });
  const view = drawer(kind);
  await flushPromises();
  if (kind === 'LEADER') await editDraft(view);
  else {
    await view.get('[data-testid="intent-name"]').setValue('新名');
    await view.get('[data-testid="intent-reason"]').setValue('修改');
  }
  await view.get('[data-testid="intent-preview"]').trigger('click');
  await flushPromises();
  expect(service.PreviewIntent).toHaveBeenCalledOnce();
  return view;
}

// 更名不扩大负责人确认的范围。
it('更名预览一次取消即可退出', async () => {
  const view = await previewDraft('RENAME');
  await view.get('[data-testid="intent-cancel"]').trigger('click');
  expect(view.emitted('close')).toHaveLength(1);
  expect(service.ApplyIntent).not.toHaveBeenCalled();
  view.unmount();
});

// 已有服务端回执时关闭不能再提示丢失本地草稿。
it.each([1, 2])('工作流已收到 %s 次回执可直接关闭', async (count) => {
  service.WorkflowPreview.mockResolvedValue({ proof: 'ok' });
  service.WorkflowChange.mockResolvedValue({
    caseId: '1',
    version: '2',
    revision: '1',
  });
  const view = await previewDraft('LEADER', 'APPROVAL');
  for (let n = 0; n < count; n++) {
    await view.get('[data-testid="intent-confirm"]').trigger('click');
    await flushPromises();
  }
  await view.get('[data-testid="intent-cancel"]').trigger('click');
  expect(view.emitted('close')).toHaveLength(1);
  expect(service.WorkflowChange).toHaveBeenCalledTimes(count);
  expect(service.ApplyIntent).not.toHaveBeenCalled();
  view.unmount();
});

// 结果未知时确认文案必须提示已发出请求，重试沿用同一请求。
it('未知结果不能误示为未提交', async () => {
  service.ApplyIntent.mockRejectedValueOnce({
    code: 503,
  }).mockResolvedValueOnce({ id: 32 });
  const view = await previewDraft('LEADER');
  const confirm = view.get('[data-testid="intent-confirm"]');
  await confirm.trigger('click');
  await flushPromises();
  await view.get('[data-testid="intent-cancel"]').trigger('click');
  expect(view.get('[data-testid="drawer-discard"]').text()).toContain(
    'osOrg.discard.unknownTitle',
  );
  await view.get('[data-testid="drawer-continue"]').trigger('click');
  await confirm.trigger('click');
  await flushPromises();
  expect(service.ApplyIntent.mock.calls[1]).toEqual(
    service.ApplyIntent.mock.calls[0],
  );
  expect(service.ApplyIntent).toHaveBeenCalledTimes(2);
  view.unmount();
});

// P73 组织停用时展示有权看的待到岗影响，禁止把拦截结果当成审批草稿。
it('停用预览逐单说明影响且无提交动作', async () => {
  service.PreviewIntent.mockResolvedValue({
    route: 'BLOCKED',
    issue: '请先核实待到岗安排',
    review: {
      guardVersion: '91',
      warnings: ['一店 12 月 31 日待到岗', '二店 1 月 2 日待到岗'],
    },
  });
  const view = drawer('DISABLE');
  await view.get('[data-testid="intent-reason"]').setValue('停止营业');
  await view.get('[data-testid="intent-preview"]').trigger('click');
  await flushPromises();
  expect(view.text()).toContain('请先核实待到岗安排');
  expect(view.text()).toContain('一店 12 月 31 日待到岗');
  expect(view.text()).toContain('二店 1 月 2 日待到岗');
  expect(view.find('[data-testid="intent-confirm"]').exists()).toBe(false);
  expect(service.WorkflowDesk).not.toHaveBeenCalled();
  expect(service.WorkflowChange).not.toHaveBeenCalled();
  expect(service.ApplyIntent).not.toHaveBeenCalled();
  view.unmount();
});

// 侧栏滑入时容器还藏着，进不了焦点。滑完必须补上，否则 Esc 也收不到。
it.each(['RENAME', 'DISABLE', 'CREATE'] as const)(
  '%s 侧栏滑完后焦点进入表单，Esc 能关',
  async (kind) => {
    const view = drawer(kind);
    await flushPromises();
    // 模拟滑入期间焦点仍留在页面上。
    (document.activeElement as HTMLElement | null)?.blur();
    const body = view.get('[data-testid="org-intent"]');
    expect(body.element.contains(document.activeElement)).toBe(false);
    view.getComponent(Drawer).vm.$emit('afterOpenChange', true);
    await flushPromises();
    expect(body.element.contains(document.activeElement)).toBe(true);
    document.activeElement?.dispatchEvent(
      new KeyboardEvent('keydown', { bubbles: true, key: 'Escape' }),
    );
    expect(view.emitted('close')).toHaveLength(1);
    view.unmount();
  },
);
