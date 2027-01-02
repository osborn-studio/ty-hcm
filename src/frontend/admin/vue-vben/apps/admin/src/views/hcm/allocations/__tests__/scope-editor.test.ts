// 使用隔离的请求替身检查预览、取消、同键重试和权限失效。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Editor from '../scope-editor.vue';

const net = vi.hoisted(() => ({
  read: vi.fn(),
  preview: vi.fn(),
  change: vi.fn(),
}));
vi.mock('#/api', () => ({
  useHcmRoles: () => ({ list: { mutateAsync: vi.fn() } }),
  useHcmAllocations: () => ({
    read: { mutateAsync: net.read },
    preview: { mutateAsync: net.preview },
    change: { mutateAsync: net.change },
  }),
}));
vi.mock('@vben/locales', () => ({ $t: (k: string) => k }));
vi.mock('../scope-review.vue', () => ({
  default: {
    name: 'Review',
    emits: ['cancel', 'back', 'confirm'],
    template: '<button data-send @click="$emit(\'confirm\')"></button>',
  },
}));

// 仅替换控件库，保留表单和抽屉内真实处理逻辑。
function inputStub() {
  return {
    props: ['value'],
    emits: ['update:value'],
    template:
      '<input :value="value" @input="$emit(\'update:value\',$event.target.value)" />',
  };
}
// 打开上限编辑器，等待角色数据就绪。
async function open() {
  const input = inputStub();
  const wrapper = mount(Editor, {
    props: { role: { id: 4, code: 'hr', state: 'ENABLED', name: 'HR' } },
    global: {
      stubs: {
        'a-button': { template: '<button><slot /></button>' },
        'a-input': input,
        'a-textarea': input,
        'a-tag': true,
        'a-checkbox': true,
        'a-select': true,
        'a-input-search': true,
      },
    },
  });
  await flushPromises();
  return wrapper;
}
// 构造一项尚未授予任何人的上限。
beforeEach(() => {
  vi.resetAllMocks();
  net.read.mockResolvedValue({
    roleId: 4,
    userId: 0,
    roleName: 'HR',
    guardVersion: '1',
    sourceVersion: 'v1',
    items: [
      {
        id: 'view',
        name: '查看',
        objects: [{ id: 's1', name: '一店' }],
        limit: [],
      },
    ],
  });
  net.preview.mockResolvedValue({
    ticket: 't',
    guardVersion: '1',
    before: [],
    after: [],
  });
});
/** 预览不提交，保留可返回修改的输入。 */
async function preview() {
  const w = await open();
  await w.get('[data-scope="until"]').setValue('2098-01-01T12:00:00');
  await w.get('[data-scope="reason"]').setValue('核验');
  await w.get('[data-scope="preview"]').trigger('click');
  await flushPromises();
  return w;
}
// 取消不额外请求。
it('只预览后取消没有确认请求', async () => {
  const w = await preview();
  w.getComponent({ name: 'Review' }).vm.$emit('cancel');
  expect(w.emitted('cancel')).toHaveLength(1);
  expect(net.change).not.toHaveBeenCalled();
  w.unmount();
});
// 超时和受理重放不得换票。
it('失败后确认沿用同一请求键，成功后回读', async () => {
  net.change
    .mockRejectedValueOnce({ code: 503 })
    .mockResolvedValueOnce({ action: 'LIMIT', guardVersion: '2' });
  const w = await preview();
  await w.get('[data-send]').trigger('click');
  await flushPromises();
  await w.get('[data-send]').trigger('click');
  await flushPromises();
  expect(net.change.mock.calls[0]).toEqual(net.change.mock.calls[1]);
  expect(net.read).toHaveBeenCalledTimes(2);
  expect(w.emitted('saved')).toHaveLength(1);
  w.unmount();
});
// 撤权后不能再点原确认。
it('失去转授资格时清空原详情和确认', async () => {
  net.change.mockRejectedValueOnce({ code: 403 });
  const w = await preview();
  await w.get('[data-send]').trigger('click');
  await flushPromises();
  expect(w.find('[data-send]').exists()).toBe(false);
  expect(w.text()).not.toContain('一店');
  expect(w.text()).toContain('hcm.scope.denied');
  w.unmount();
});

// 变更已经受理，回读错误时不能把提交当作失败而要求再写一次。
it.each([403, 503])('受理后回读 %i 时清空明细且只能重新读取', async (code) => {
  net.change.mockResolvedValueOnce({ action: 'LIMIT', guardVersion: '2' });
  const w = await preview();
  net.read.mockRejectedValueOnce({ code });
  await w.get('[data-send]').trigger('click');
  await flushPromises();
  expect(w.emitted('saved')).toBeUndefined();
  expect(w.find('[data-send]').exists()).toBe(false);
  expect(w.text()).not.toContain('一店');
  expect(w.text()).toContain('hcm.scope.accepted');
  if (code === 403) expect(w.text()).toContain('hcm.scope.denied');
  await w.get('[role="alert"] button').trigger('click');
  await flushPromises();
  expect(net.change).toHaveBeenCalledTimes(1);
  expect(net.read).toHaveBeenCalledTimes(3);
  expect(w.emitted('saved')).toHaveLength(1);
  w.unmount();
});

// 申请只存为待核时，表单清空并说明还没有生效，不能提示重试，也不能通知父页面已保存。
it('存为待核时清空配置和票据，不按失败或成功提示', async () => {
  net.change.mockRejectedValueOnce({ code: 409, reason: 'GRANT_HELD' });
  const w = await preview();
  await w.get('[data-send]').trigger('click');
  await flushPromises();
  expect(w.get('[data-scope="held"]').text()).toContain('hcm.scope.held');
  expect(w.find('[role="alert"]').exists()).toBe(false);
  expect(w.find('[data-send]').exists()).toBe(false);
  expect(w.find('[data-scope="reason"]').exists()).toBe(false);
  // 没有在读取，不能一直显示读取中。
  expect(w.find('[aria-busy="true"]').exists()).toBe(false);
  expect(w.text()).not.toContain('一店');
  expect(w.emitted('saved')).toBeUndefined();
  expect(net.change).toHaveBeenCalledOnce();
  expect(net.read).toHaveBeenCalledOnce();
  w.unmount();
});

it('其他版本冲突仍要求重新读取，不当作待核', async () => {
  net.change.mockRejectedValueOnce({ code: 409, reason: 'SCOPE_CONFLICT' });
  const w = await preview();
  await w.get('[data-send]').trigger('click');
  await flushPromises();
  expect(w.find('[data-scope="held"]').exists()).toBe(false);
  expect(w.get('[role="alert"]').text()).toContain('hcm.scope.stale');
  w.unmount();
});
