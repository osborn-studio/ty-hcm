// 直接驱动原目录数据源，故障、失权、未选账均不得误用其他来源。
import { defineComponent, h, reactive } from 'vue';

import { mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { useDirectory } from '../../../directory/data';

const service = vi.hoisted(() => ({
  tree: vi.fn(),
  directory: vi.fn(),
  visible: vi.fn(),
}));
const grants = [
  'hcm:books:enabled',
  'directory:org:read',
  'directory:org:write',
];
const access = reactive({ accessCodes: [...grants] });
vi.mock('@vben/stores', () => ({
  useAccessStore: () => access,
  useUserStore: () => ({ userInfo: { id: 7 } }),
}));
vi.mock('#/api/composables/directory', () => ({
  listDirectory: service.directory,
}));
vi.mock('#/api/composables/enterprise-roles', () => ({
  listDefinitions: vi.fn(),
}));
vi.mock('#/api/client', () => ({
  hcmApiClient: {
    enterpriseOrg: { ReadTree: service.tree, ReadVisibleTree: service.visible },
  },
}));

// 测试 Vue 加载、授权变化与生命周期清理。
function host() {
  let directory!: ReturnType<typeof useDirectory>;
  const app = mount(
    defineComponent({
      setup() {
        directory = useDirectory('org');
        return () => h('div');
      },
    }),
  );
  return { app, directory };
}
beforeEach(() => {
  vi.resetAllMocks();
  access.accessCodes = [...grants];
  service.directory.mockResolvedValue({ items: [{ id: 99, status: 'ON' }] });
});

it('有选账资格但未启用历史源时保持通用目录可用', async () => {
  service.tree.mockResolvedValue({ managed: false });
  const { app, directory } = host();
  await directory.load();
  expect(service.tree).toHaveBeenCalledOnce();
  expect(service.directory).toHaveBeenCalledOnce();
  expect(directory.writable.value).toBe(true);
  expect(directory.rows.value).toEqual([{ id: 99, status: 'ON' }]);
  app.unmount();
});

it('无选账模式或组织只读时不探测企业树', async () => {
  for (const missing of grants) {
    access.accessCodes = grants.filter((entry) => entry !== missing);
    const { app, directory } = host();
    await directory.load();
    expect(service.tree).not.toHaveBeenCalled();
    app.unmount();
  }
});

it('尚待选账时阻断两类目录调用', async () => {
  access.accessCodes = [...grants, 'hcm:books:required'];
  const { app, directory } = host();
  await directory.load();
  expect(service.tree).not.toHaveBeenCalled();
  expect(service.directory).not.toHaveBeenCalled();
  expect(directory.failure.value).toBe('denied');
  app.unmount();
});

it.each([403, 500])(
  '读取企业树失败 %s 时拒绝降级或保留旧记录',
  async (code) => {
    service.tree.mockRejectedValue({ code });
    const { app, directory } = host();
    await directory.load();
    expect(directory.failure.value).toBe(code === 403 ? 'denied' : 'failure');
    expect(directory.writable.value).toBe(false);
    expect(directory.rows.value).toEqual([]);
    expect(service.directory).not.toHaveBeenCalled();
    app.unmount();
  },
);

// 旧账号和账套的迟到响应一律丢弃，不允许触发第二次通用目录查询。
it('失权期间到达的未接入答复不能重新加载通用目录', async () => {
  let complete!: () => void;
  service.tree.mockImplementation(
    () =>
      new Promise((resolve) => {
        complete = () => resolve({ managed: false });
      }),
  );
  const { app, directory } = host();
  const pending = directory.load();
  access.accessCodes = ['hcm:books:enabled', 'directory:org:read'];
  await app.vm.$nextTick();
  complete();
  await pending;
  expect(service.directory).not.toHaveBeenCalled();
  expect(directory.failure.value).toBe('denied');
  expect(directory.rows.value).toEqual([]);
  app.unmount();
});

// 所有同名记录按 Holo 稳定编号和历史父编号识别。
const snapshot = {
  managed: true,
  day: '2026-01-15',
  today: '2026-01-16',
  guardVersion: '91',
  items: [
    { kind: 'SINGLE', node: { id: 8, name: '单体公司', status: 'ON' } },
    {
      kind: 'STORE',
      brand: '茶',
      pathName: '单体公司 / 南店',
      node: { id: 32, parentId: 8, code: 'A', name: '南店', status: 'ON' },
    },
    {
      kind: 'STORE',
      brand: '茶',
      pathName: '单体公司 / 南店',
      node: { id: 33, parentId: 8, code: 'B', name: '南店', status: 'ON' },
    },
  ],
};
it('按企业日读取历史，同名不合并，筛选保留原路径与上级，禁用通用写入', async () => {
  service.tree.mockResolvedValue(snapshot);
  const { app, directory } = host();
  directory.keyword.value = ' 南店 ';
  await directory.observe('2026-01-15');
  expect(service.tree).toHaveBeenCalledWith({ day: '2026-01-15' });
  expect(service.directory).not.toHaveBeenCalled();
  expect(directory.writable.value).toBe(false);
  expect(directory.canReview.value).toBe(false);
  expect(directory.rows.value.map((row) => row.id)).toEqual([32, 33]);
  expect(directory.rows.value[0]).toMatchObject({
    parentId: 8,
    history: { pathName: '单体公司 / 南店', brand: '茶' },
  });
  expect(directory.total.value.text).toBe('2');
  expect(directory.options.value.org).toHaveLength(3);
  app.unmount();
});
it('今天可以核准办理但不能通用保存，撤权同时清除旧快照、核准件、候选', async () => {
  service.tree.mockResolvedValue({ ...snapshot, day: snapshot.today });
  const { app, directory } = host();
  await directory.load();
  expect(service.tree).toHaveBeenCalledWith({ day: '' });
  expect(directory.canReview.value).toBe(true);
  expect(directory.writable.value).toBe(false);
  access.accessCodes = ['directory:org:read', 'hcm:books:enabled'];
  await app.vm.$nextTick();
  expect(directory.history.value).toBeUndefined();
  expect(directory.options.value.org).toEqual([]);
  expect(directory.canReview.value).toBe(false);
  app.unmount();
});

it('分支只读使用独立读取，拒绝后不回退通用或管理目录', async () => {
  access.accessCodes = ['hcm:books:enabled', 'directory:org:read'];
  service.visible.mockResolvedValueOnce({
    ...snapshot,
    managed: true,
    limited: true,
    leadersVisible: false,
  });
  const { app, directory } = host();
  await directory.load();
  expect(service.visible).toHaveBeenCalledWith({ day: '' });
  expect(directory.history.value?.limited).toBe(true);
  expect(directory.canReview.value).toBe(false);
  expect(service.tree).not.toHaveBeenCalled();
  service.visible.mockRejectedValueOnce({ code: 403 });
  await directory.load();
  expect(directory.rows.value).toEqual([]);
  expect(service.directory).not.toHaveBeenCalled();
  app.unmount();
});

it('受限只读的历史日只传 visible-tree，不降级管理树补查', async () => {
  access.accessCodes = ['hcm:books:enabled', 'directory:org:read'];
  service.visible.mockRejectedValue({ code: 403 });
  const { app, directory } = host();
  await directory.observe('2026-01-15');
  expect(service.visible).toHaveBeenCalledWith({ day: '2026-01-15' });
  expect(directory.failure.value).toBe('denied');
  expect(service.tree).not.toHaveBeenCalled();
  expect(service.directory).not.toHaveBeenCalled();
  app.unmount();
});

// 普通只读账号只拿今天，历史请求被拒绝后连同旧计数和候选一起清除。
it('普通 HR 今日、历史拒绝且不补查', async () => {
  access.accessCodes = grants.slice(0, 2);
  service.visible
    .mockResolvedValueOnce({
      ...snapshot,
      day: snapshot.today,
      limited: true,
      historyAllowed: false,
      leadersVisible: false,
    })
    .mockRejectedValueOnce({ code: 403 });
  const { app, directory } = host();
  await directory.load();
  expect(directory.rows.value).toHaveLength(3);
  await directory.observe(snapshot.day);
  expect(service.visible).toHaveBeenLastCalledWith({ day: snapshot.day });
  expect(directory.failure.value).toBe('denied');
  expect(directory.options.value.org).toEqual([]);
  expect(directory.roots.value).toBe('0');
  expect(directory.total.value.size).toBe(0);
  expect(service.tree).not.toHaveBeenCalled();
  expect(service.directory).not.toHaveBeenCalled();
  app.unmount();
});
