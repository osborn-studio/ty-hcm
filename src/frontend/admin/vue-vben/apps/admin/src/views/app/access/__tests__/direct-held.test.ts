// 个人授权只存为待核时，既不能提示失败重试，也不能提示已办理完成。
import { flushPromises, mount } from '@vue/test-utils';
import { message, Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import AccessDrawer from '../access-drawer.vue';
import { messages } from '../messages';

const api = vi.hoisted(() => ({
  ReadAccess: vi.fn(),
  PreviewDirect: vi.fn(),
  ApplyDirect: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({
    t: (key: keyof (typeof messages)['zh-CN']) => messages['zh-CN'][key] ?? key,
  }),
}));

// 请求层把服务端错误体原样抛出，页面按原因码区分待核和版本冲突。
const held = { code: 409, reason: 'GRANT_HELD', message: '新授权已存为待核' };
const panel = {
  userId: 12,
  bookId: '6',
  guardVersion: '77',
  revision: 'r1',
  timeZone: 'Asia/Shanghai',
  catalog: {
    bookId: '6',
    items: [
      { id: 'shift', name: '排班查看', objects: [{ id: 'A', name: '甲店' }] },
    ],
  },
};
const impact = {
  action: 'GRANT',
  effect: 'ALLOW',
  itemName: '排班查看',
  objectName: '甲店',
  until: '2099-12-01T10:00:00Z',
};

// 保留真实抽屉和直授编辑器，只替换传送容器。
function openDrawer() {
  return mount(AccessDrawer, {
    props: {
      actor: 8,
      row: { id: 12, status: 'NORMAL', realname: '合成店长' },
    },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
}
let view: ReturnType<typeof openDrawer>;
function field(id: string) {
  return view.get(`[data-testid=direct-${id}]`);
}

// 填完整份申请并取得预览。
async function preview() {
  for (const [id, value] of [
    ['item', 'shift'],
    ['object', 'A'],
  ] as const) {
    field(id).getComponent(Select).vm.$emit('update:value', value);
    await view.vm.$nextTick();
  }
  await field('until').setValue('2099-12-01T18:00');
  await field('date-from').setValue('2099-12-01');
  await field('date-to').setValue('2099-12-01');
  await field('reason').setValue('临时排班');
  await field('preview').trigger('click');
  await flushPromises();
}
const done = vi.spyOn(message, 'success');
beforeEach(async () => {
  vi.clearAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('6');
  api.ReadAccess.mockResolvedValue(panel);
  api.PreviewDirect.mockResolvedValue(impact);
  view = openDrawer();
  await flushPromises();
});
afterEach(() => {
  view.unmount();
  bookEpoch.logout();
});

// 待核时表单恢复为空白，页面不得留下可以再次提交的原申请。
function expectHeld() {
  expect(field('held').text()).toContain(
    '已存为待核，要由另一位系统管理员核准后才生效',
  );
  expect(view.find('[data-testid=direct-issue]').exists()).toBe(false);
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  for (const id of ['until', 'date-from', 'date-to'])
    expect((field(id).element as HTMLInputElement).value).toBe('');
  expect((field('reason').element as HTMLTextAreaElement).value).toBe('');
  expect(done).not.toHaveBeenCalled();
  expect(api.ReadAccess).toHaveBeenCalledOnce();
}

it('确认后存为待核，清空表单并说明要由另一位管理员核准', async () => {
  api.ApplyDirect.mockRejectedValueOnce(held);
  await preview();
  await field('confirm').trigger('click');
  await flushPromises();
  expectHeld();
  expect(api.ApplyDirect).toHaveBeenCalledOnce();
  // 开始下一份申请后不再沿用上一份的待核提示。
  await field('preview').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid=direct-held]').exists()).toBe(false);
  expect(view.find('[data-testid=direct-issue]').exists()).toBe(true);
});

it('回执丢失后按原申请重试，得到待核结果时同样清空', async () => {
  api.ApplyDirect.mockRejectedValueOnce(new Error('network'));
  await preview();
  await field('confirm').trigger('click');
  await flushPromises();
  expect(field('issue').text()).toContain('按原申请重试');
  api.ApplyDirect.mockRejectedValueOnce(held);
  await field('confirm').trigger('click');
  await flushPromises();
  expectHeld();
  expect(api.ApplyDirect.mock.calls[1]).toEqual(api.ApplyDirect.mock.calls[0]);
});

it('其他版本冲突仍要求刷新核对，不当作待核', async () => {
  api.ApplyDirect.mockRejectedValueOnce({
    code: 409,
    reason: 'SCOPE_CONFLICT',
  });
  await preview();
  await field('confirm').trigger('click');
  await flushPromises();
  expect(view.find('[data-testid=direct-held]').exists()).toBe(false);
  expect(field('issue').text()).toContain('已变化');
});

// 确认以前就要知道还缺一位核准人，不能等提交后才说。
it.each([true, false])('预览待核标记为 %s 时按结果提示', async (pending) => {
  api.PreviewDirect.mockResolvedValue({ ...impact, pending });
  await preview();
  const note = view.find('[data-testid=direct-pending]');
  expect(note.exists()).toBe(pending);
  if (pending) expect(note.text()).toBe('osAccess.hold.pending');
  expect(field('confirm').attributes('disabled')).toBeUndefined();
});
