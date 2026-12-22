// 使用合成预览与账号状态验证管理人交接，不写真实账户。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Coverage from '../admin-coverage.vue';

const service = vi.hoisted(() => ({
  read: vi.fn(),
  preview: vi.fn(),
  change: vi.fn(),
}));
vi.mock('#/api', () => ({ useHcmAdministration: () => service }));
vi.mock('@vben/locales', () => ({ $t: (k: string) => k }));

// 每轮申请只允许一名接替人。
const status = {
  actions: ['HANDOVER', 'REMOVE'],
  userId: 9,
  username: 'manager',
  personKey: 'P02',
  bookName: '甲公司',
  guardVersion: '3',
  actorUntil: '2099-01-01T00:00:00Z',
  gapAt: '2099-01-01T00:00:00Z',
};
beforeEach(() => {
  vi.resetAllMocks();
  service.read.mockResolvedValue(status);
  service.preview.mockImplementation(async (input) => ({
    ...status,
    action: input.action,
    ticket: 'proof',
    gapBefore: status.gapAt,
    gapAfter: status.gapAt,
  }));
});
// 输入框保留原生语义，按钮使用插槽。
async function open() {
  const w = mount(Coverage, {
    props: { userId: 9 },
    global: {
      stubs: { 'a-button': { template: '<button><slot/></button>' } },
    },
  });
  await flushPromises();
  return w;
}
// 预览不提交。
async function review() {
  const w = await open();
  await w.get('[data-admin="HANDOVER"]').trigger('click');
  await w.get('[data-admin="reason"]').setValue('工作交接');
  await w.get('[data-admin="preview"]').trigger('click');
  await flushPromises();
  return w;
}
it('选择接替者时展示账套和缺口，取消不写入', async () => {
  const w = await review();
  expect(w.text()).toContain('甲公司');
  expect(w.text()).toContain('hcm.admin.gapAfter');
  await w.get('[data-admin="cancel"]').trigger('click');
  expect(service.change).not.toHaveBeenCalled();
  expect(w.find('[data-admin="confirm"]').exists()).toBe(false);
  w.unmount();
});
it('确认失败后只重试原指令，交接后退出管理页面', async () => {
  const w = await review();
  service.change.mockRejectedValueOnce({ code: 503 }).mockResolvedValueOnce({
    released: true,
    action: 'HANDOVER',
    guardVersion: '4',
  });
  for (let i = 0; i < 2; i++) {
    await w.get('[data-admin="confirm"]').trigger('click');
    await flushPromises();
  }
  expect(service.change.mock.calls[0]).toEqual(service.change.mock.calls[1]);
  expect(Object.keys(service.change.mock.calls[0]?.[0]).sort()).toEqual([
    'action',
    'requestKey',
    'ticket',
    'userId',
  ]);
  expect(w.emitted('released')).toHaveLength(1);
  w.unmount();
});
it('失权后清除待确认的人员和按钮', async () => {
  const w = await review();
  service.change.mockRejectedValueOnce({ code: 403 });
  await w.get('[data-admin="confirm"]').trigger('click');
  await flushPromises();
  expect(w.text()).not.toContain('P02');
  expect(w.find('[data-admin="confirm"]').exists()).toBe(false);
  w.unmount();
});
it('增设管理员不能超出当前管理上限', async () => {
  service.read.mockResolvedValueOnce({
    ...status,
    actions: ['ADD'],
    ceilingUntil: status.actorUntil,
  });
  const w = await open();
  await w.get('[data-admin="ADD"]').trigger('click');
  await w.get('[data-admin="reason"]').setValue('补充管理人');
  await w.get('[data-admin="until"]').setValue('2100-01-01T12:00');
  await w.get('[data-admin="preview"]').trigger('click');
  expect(service.preview).not.toHaveBeenCalled();
  expect(w.text()).toContain('hcm.admin.timeError');
  w.unmount();
});
it('接替缺口须重新选择时刻后预览', async () => {
  service.preview.mockRejectedValueOnce({ code: 409, reason: 'ADMIN_GAP' });
  const w = await review();
  expect(w.text()).toContain('hcm.admin.gapError');
  expect(w.find('[data-admin="confirm"]').exists()).toBe(false);
  w.unmount();
});
