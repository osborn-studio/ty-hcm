// 本人范围到期后，父层先调用各区既有清场重读，并丢弃跨账和迟到事件。
import { defineComponent, nextTick, onMounted } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { Alert, Button, Empty } from 'ant-design-vue';
import { afterEach, expect, it, vi } from 'vitest';

import PersonalScopes from '#/views/hcm/home/personal-scopes.vue';

import Workbench from '../index.vue';

const reloadAccess = vi.hoisted(() => vi.fn());
const reloadWork = vi.hoisted(() => vi.fn());
vi.mock('@vben/common-ui', () => ({
  Page: defineComponent({ template: '<div><slot /></div>' }),
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({ accessCodes: [], accessMenus: [] }),
  useUserStore: () => ({ userInfo: { id: 3, realname: '虚构员工' } }),
}));
vi.mock('@vben/utils', () => ({ findMenuByPath: () => false }));
vi.mock('../../books/use-books', () => ({
  useBooks: () => ({
    enabled: { value: true },
    session: {
      items: [{ id: '1', name: '虚构上海账' }],
      state: { bookId: '1' },
      openings: [],
      load: vi.fn(),
    },
  }),
}));

const WorkflowStub = defineComponent({
  name: 'WorkflowDesk',
  setup() {
    onMounted(reloadWork);
    return () => null;
  },
});
const AccessStub = defineComponent({
  name: 'MyAccess',
  setup() {
    onMounted(reloadAccess);
    return () => null;
  },
});
const ScopesStub = defineComponent({
  name: 'HcmPersonalScopes',
  emits: ['expiry'],
  template: '<div />',
});

it('到期先清场再分别重读案例和流程，跨账及重复事件无效', async () => {
  const view = mount(Workbench, {
    global: {
      stubs: {
        WorkflowDesk: WorkflowStub,
        MyAccess: AccessStub,
        PersonalScopes: ScopesStub,
        RouterLink: true,
      },
    },
  });
  await flushPromises();
  const scopes = view.findComponent(ScopesStub);
  reloadAccess.mockClear();
  reloadWork.mockClear();
  scopes.vm.$emit('expiry', { bookId: '2', generation: 2 });
  await nextTick();
  expect(reloadAccess).not.toHaveBeenCalled();
  expect(reloadWork).not.toHaveBeenCalled();
  scopes.vm.$emit('expiry', { bookId: '1', generation: 2 });
  await nextTick();
  expect(reloadAccess).toHaveBeenCalledTimes(1);
  expect(reloadWork).toHaveBeenCalledTimes(1);
  scopes.vm.$emit('expiry', { bookId: '1', generation: 1 });
  await nextTick();
  expect(reloadAccess).toHaveBeenCalledTimes(1);
  expect(reloadWork).toHaveBeenCalledTimes(1);
  view.unmount();
});

// 仅隔离请求边界，真实挂载三个分区及其读写控制。
const reads = vi.hoisted(() => ({
  mine: vi.fn(),
  ListMyAccess: vi.fn(),
  UseAccess: vi.fn(),
  WorkflowDesk: vi.fn(),
  WorkflowDetail: vi.fn(),
  WorkflowChange: vi.fn(),
}));
vi.mock('#/api', () => ({
  useHcmAllocations: () => ({ mine: { mutateAsync: reads.mine } }),
}));
vi.mock('#/api/composables/enterprise-access', () => ({
  enterpriseAccess: reads,
}));
vi.mock('#/api/composables/enterprise-workflow', () => ({ workflow: reads }));
vi.mock('#/store/book-selection', async (source) => ({
  ...(await source<object>()),
  createBookFence: () => {
    let version = 0;
    return {
      invalidate: () => version++,
      capture: () => version,
      current: (n: number) => n === version,
    };
  },
}));
afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
});

// 第一份来源结束后，另一份独立来源在新挂载中再次到期。
function result(second: number, remaining: number) {
  const evaluatedAt = `2026-12-31T07:59:5${second}Z`;
  const items = Array.from({ length: remaining }, (_, i) => ({
    roleId: String(i + 1),
    itemId: 'synthetic',
    objectId: 'store',
    itemName: '查看',
    objectName: '门店',
    until: `2026-12-31T07:59:5${second + i + 1}Z`,
  }));
  return {
    context: { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt },
    items,
    total: String(remaining),
  };
}

// 真实操作打开查看正文和流程，再保持后续读请求在途检验清场顺序。
function prepareReads() {
  reads.mine
    .mockResolvedValueOnce(result(0, 2))
    .mockResolvedValueOnce(result(1, 1))
    .mockResolvedValueOnce(result(2, 0));
  reads.ListMyAccess.mockResolvedValueOnce({
    cases: [
      { id: 'A', title: '查看' },
      { id: 'B', title: '合成下载', download: true },
    ],
  }).mockImplementation(() => new Promise(() => {}));
  reads.UseAccess.mockResolvedValue({
    decision: { allowed: true, reason: 'ALLOWED', auditId: 'ok' },
    text: '旧正文',
  });
  const item = { caseId: '11', title: '虚构待办', revision: '1' };
  reads.WorkflowDesk.mockResolvedValueOnce({
    bookId: '1',
    items: [item],
  }).mockImplementation(() => new Promise(() => {}));
  reads.WorkflowDetail.mockResolvedValue({ item });
}

// 三区各查一次，不自动办理业务。
function verifyReads(times: number) {
  for (const read of [reads.mine, reads.ListMyAccess, reads.WorkflowDesk]) {
    expect(read).toHaveBeenCalledTimes(times);
  }
  expect(reads.UseAccess).toHaveBeenCalledTimes(1);
  expect(reads.WorkflowChange).not.toHaveBeenCalled();
}

it('实装父子到期清正文、下载及流程，各区仅重读一次，同账重挂仍能再次到期', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  prepareReads();
  const view = mount(Workbench, {
    global: {
      components: { AAlert: Alert, AButton: Button, AEmpty: Empty },
      stubs: { RouterLink: true, WorkDetail: true },
    },
  });
  await flushPromises();
  await view.get('[data-testid="use-case"]').trigger('click');
  await view.get('[data-testid="work-open-11"]').trigger('click');
  await flushPromises();
  expect(view.text()).toContain('旧正文');
  const details =
    '[data-testid="case-text"],[data-testid="download-case"],[data-testid="work-close"]';
  expect(view.findAll(details)).toHaveLength(3);
  verifyReads(1);
  for (const n of [2, 3]) {
    const child = view.getComponent(PersonalScopes);
    await vi.advanceTimersByTimeAsync(1000);
    await flushPromises();
    expect(view.findAll(details)).toHaveLength(0);
    expect(view.text()).not.toContain('旧正文');
    expect(view.getComponent(PersonalScopes).vm).not.toBe(child.vm);
    verifyReads(n);
  }
  view.unmount();
});
