// 工作台从真实生成接口接收授权快照，不能借浏览器状态决定操作资格。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import WorkflowDesk from '../workflow-desk.vue';

const api = vi.hoisted(() => ({
  WorkflowDesk: vi.fn(),
  WorkflowDetail: vi.fn(),
  WorkflowFile: vi.fn(),
  WorkflowChange: vi.fn(),
  WorkflowPreview: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseWorkflow: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
const item = {
  caseId: '7',
  revision: 3,
  version: '4',
  title: '合成变更',
  state: 'PENDING',
  business: 'CREATE',
  generation: 2,
  actions: ['APPROVE'],
};
const desk = {
  bookId: '1',
  pending: '1',
  items: [item],
  total: '1',
  snapshot: 'version',
};
const detail = {
  item,
  form: { organization: { name: item.title, reason: '开立分部' } },
};

beforeEach(() => {
  vi.resetAllMocks();
  api.WorkflowDesk.mockResolvedValue(desk);
  api.WorkflowDetail.mockResolvedValue(detail);
});
afterEach(() => {
  vi.restoreAllMocks();
});

// 按当前原单处理，绝不信任前端提供角色。
it('审批只能使用后端动作并携带相同预览号和代次', async () => {
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  await page.get('[data-testid="work-open-7"]').trigger('click');
  await flushPromises();
  expect(page.text()).toContain('开立分部');
  expect(page.find('[data-testid="work-RETURN"]').exists()).toBe(false);
  api.WorkflowPreview.mockResolvedValue({
    proof: 'fixed',
    reviewers: ['复核员'],
  });
  api.WorkflowChange.mockResolvedValue({
    caseId: '7',
    state: 'APPROVED',
    execution: 'READY',
  });
  await page.get('[data-testid="work-APPROVE"]').trigger('click');
  await flushPromises();
  expect(api.WorkflowChange).not.toHaveBeenCalled();
  await page.get('[data-testid="work-confirm"]').trigger('click');
  await flushPromises();
  const preview = api.WorkflowPreview.mock.calls[0]?.[0];
  expect(preview).toMatchObject({
    caseId: '7',
    revision: 3,
    version: '4',
    generation: 2,
    action: 'APPROVE',
  });
  expect(api.WorkflowChange).toHaveBeenCalledWith({
    ...preview,
    proof: 'fixed',
  });
  page.unmount();
});

// 失去当前账套时，旧页面返回的原文不得重新出现。
it('失去授权后不接收迟到的原单详情', async () => {
  let resolve!: (v: unknown) => void;
  api.WorkflowDetail.mockReturnValueOnce(
    new Promise((r) => {
      resolve = r;
    }),
  );
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  await page.get('[data-testid="work-open-7"]').trigger('click');
  api.WorkflowDesk.mockResolvedValue({ ...desk, items: [], total: '0' });
  window.dispatchEvent(new Event('focus'));
  await flushPromises();
  resolve(detail);
  await flushPromises();
  expect(page.text()).not.toContain('开立分部');
  expect(page.text()).not.toContain('合成变更');
  page.unmount();
});

it('待办返回恢复原筛选、位置和触发焦点', async () => {
  const host = document.createElement('div');
  document.body.append(host);
  document.documentElement.scrollTop = 120;
  const page = mount(WorkflowDesk, {
    props: { bookId: '1' },
    attachTo: host,
  });
  await flushPromises();
  const trigger = page.get('[data-testid="work-open-7"]');
  (trigger.element as HTMLElement).focus();
  await trigger.trigger('click');
  await flushPromises();
  await page.get('[data-testid="work-close"]').trigger('click');
  await flushPromises();

  expect(document.activeElement?.getAttribute('data-testid')).toBe(
    'work-open-7',
  );
  expect(document.documentElement.scrollTop).toBe(120);
  expect(
    page.get('[data-testid="work-tab-all"]').attributes('aria-pressed'),
  ).toBe('true');
  page.unmount();
  host.remove();
});

it('不同账套响应与无权限菜单不可见', async () => {
  const page = mount(WorkflowDesk, { props: { bookId: '2' } });
  await flushPromises();
  expect(page.text()).not.toContain('合成变更');
  expect(page.find('[data-testid="work-rules"]').exists()).toBe(false);
  page.unmount();
});

const organizationChoice = {
  brand: 'pine',
  code: 'STORE-01',
  id: 'scope-1',
  kind: 'STORE',
  name: '滨江店',
  orgId: 31,
};

// 新业务的组织页入口不能被旧工作台的新建表单复制开放。
it('只有组织页新业务候选时不显示旧新建入口', async () => {
  api.WorkflowDesk.mockResolvedValue({
    ...desk,
    forms: ['UPDATE', 'DISABLE', 'MERGE'].map((business) => ({
      ...organizationChoice,
      business,
    })),
  });
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  expect(page.find('[data-testid="work-new"]').exists()).toBe(false);
  page.unmount();
});

// 混合候选下，旧新建表单也只列出 CREATE、MOVE。
it('旧新建表单过滤组织页发起业务', async () => {
  api.WorkflowDesk.mockResolvedValue({
    ...desk,
    forms: ['CREATE', 'MOVE', 'UPDATE', 'DISABLE', 'MERGE'].map((business) => ({
      ...organizationChoice,
      business,
    })),
  });
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  await page.get('[data-testid="work-new"]').trigger('click');
  const options = page
    .get('[data-testid="work-scope"]')
    .findAll('option')
    .map((option) => option.text());
  expect(options.some((text) => text.includes('CREATE'))).toBe(true);
  expect(options.some((text) => text.includes('MOVE'))).toBe(true);
  for (const business of ['UPDATE', 'DISABLE', 'MERGE']) {
    expect(options.some((text) => text.includes(business))).toBe(false);
  }
  page.unmount();
});

// 新业务原单仍可提交，但 SAVE 不得进入旧 CREATE 编辑器覆盖服务端草稿。
it('新业务草稿只读打开并保留提交动作', async () => {
  const draftItem = {
    ...item,
    caseId: '9',
    business: 'UPDATE',
    state: 'DRAFT',
    actions: ['SAVE', 'SUBMIT'],
  };
  api.WorkflowDesk.mockResolvedValue({ ...desk, items: [draftItem] });
  api.WorkflowDetail.mockResolvedValue({
    item: draftItem,
    form: {
      business: 'UPDATE',
      objectId: 'scope-1',
      fields: ['name', 'leaderId'],
      guardVersion: '8',
      clearLeader: true,
      organization: {
        action: 'UPDATE',
        orgId: 31,
        name: '滨江旗舰店',
        leaderId: 0,
        effectiveOn: '2026-12-21',
        reason: '组织调整',
      },
    },
  });
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  await page.get('[data-testid="work-open-9"]').trigger('click');
  await flushPromises();
  expect(page.find('[data-testid="work-detail"]').exists()).toBe(true);
  expect(page.find('[data-testid="work-SAVE"]').exists()).toBe(false);
  expect(page.find('[data-testid="work-editor"]').exists()).toBe(false);
  expect(page.find('[data-testid="work-SUBMIT"]').exists()).toBe(true);
  page.unmount();
});

// 原 CREATE、MOVE 草稿继续编辑，负责人随原表单一并保存。
it.each(['CREATE', 'MOVE'])('%s 草稿编辑不会丢失负责人', async (business) => {
  const editableItem = { ...item, business, actions: ['SAVE', 'SUBMIT'] };
  api.WorkflowDesk.mockResolvedValue({
    ...desk,
    forms: [{ ...organizationChoice, business }],
  });
  api.WorkflowDetail.mockResolvedValue({
    item: editableItem,
    form: {
      business,
      objectId: 'scope-1',
      fields: undefined,
      guardVersion: undefined,
      clearLeader: undefined,
      evidenceId: '',
      organization: {
        action: business,
        orgId: business === 'MOVE' ? 31 : undefined,
        parentId: 31,
        name: '滨江店',
        code: 'STORE-01',
        kind: 'STORE',
        leaderId: 88,
        effectiveOn: '2026-12-21',
        reason: '保留负责人',
      },
    },
  });
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  await page.get('[data-testid="work-open-7"]').trigger('click');
  await flushPromises();
  await page.get('[data-testid="work-SAVE"]').trigger('click');
  await page.get('[data-testid="work-save"]').trigger('submit');
  await flushPromises();
  const saved = api.WorkflowChange.mock.calls[0]?.[0];
  expect(saved.form.organization.leaderId).toBe(88);
  expect(saved.form.fields).toBeUndefined();
  expect(saved.form.guardVersion).toBeUndefined();
  page.unmount();
});

// 当前节点动作每次取自详情，详情撤回立即抹掉旧标题。
it('流程重复打开按当前节点动作，404 清场', async () => {
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  await page.get('[data-testid=work-open-7]').trigger('click');
  await flushPromises();
  expect(page.find('[data-testid=work-APPROVE]').exists()).toBe(true);
  await page.get('[data-testid=work-close]').trigger('click');
  api.WorkflowDetail.mockRejectedValueOnce({ code: 404 });
  await page.get('[data-testid=work-open-7]').trigger('click');
  await flushPromises();
  expect(api.WorkflowDetail).toHaveBeenCalledTimes(2);
  expect(page.text()).not.toContain(item.title);
  expect(page.find('[data-testid=work-APPROVE]').exists()).toBe(false);
  expect(page.emitted('lost')).toBeTruthy();
  page.unmount();
});
// 流程计数仅采用服务端十进制，不可解析时不显示假零。
it.each(['-1', 'x', 1, null])(
  '异常待办数字 %# 禁止作为组合零',
  async (pending) => {
    api.WorkflowDesk.mockResolvedValue({ ...desk, pending });
    const page = mount(WorkflowDesk, { props: { bookId: '1' } });
    await flushPromises();
    expect(page.emitted('checked')).toBeUndefined();
    expect(page.text()).toContain('failed');
    page.unmount();
  },
);
