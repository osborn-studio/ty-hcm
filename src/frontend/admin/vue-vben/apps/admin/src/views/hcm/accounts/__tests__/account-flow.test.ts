// 通过受控父组件验证开户口令、复核重试和撤权。
import { randomBytes } from 'node:crypto';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import AccountFlow from '../account-flow.vue';

const mock = vi.hoisted(() => ({
  preview: vi.fn(),
  change: vi.fn(),
  encrypt: vi.fn(),
  people: vi.fn(),
}));
vi.mock('@vben/locales', () => ({ $t: (k: string) => k }));
vi.mock('#/stores/password', () => ({ encryptPassword: mock.encrypt }));
vi.mock('#/api', () => ({
  useHcmAccounts: () => ({
    preview: { mutateAsync: mock.preview, reset: vi.fn() },
    change: { mutateAsync: mock.change, reset: vi.fn() },
    people: { mutateAsync: mock.people },
  }),
}));
vi.mock('../account-editor.vue', () => ({
  default: {
    name: 'Editor',
    props: ['initial'],
    emits: ['preview', 'cancel'],
    template: '<span>editing</span>',
  },
}));
vi.mock('../account-summary.vue', () => ({
  default: {
    name: 'Summary',
    emits: ['back', 'cancel', 'confirm'],
    template: '<span>reviewing</span>',
  },
}));

// 口令仅由测试进程临时生成。
function draft() {
  return {
    username: 'member',
    realname: '新用户',
    password: randomBytes(14).toString('hex'),
    personKey: '',
    reason: '新入职',
  };
}
beforeEach(() => {
  vi.clearAllMocks();
  mock.encrypt.mockReturnValue(randomBytes(18).toString('base64'));
  mock.preview.mockResolvedValue({
    action: 'CREATE',
    ticket: crypto.randomUUID(),
    guardVersion: '1',
    assignments: '0',
    delegations: '0',
  });
});

// 只将传输密文交给请求层，确认不带口令及普通表单字段。
it('新增预览后使用原请求重试，回执触发父组件回读', async () => {
  const wrapper = mount(AccountFlow, { props: { action: 'CREATE' } });
  const input = draft();
  wrapper.getComponent({ name: 'Editor' }).vm.$emit('preview', input);
  await flushPromises();
  expect(mock.encrypt).toHaveBeenCalledWith(input.password);
  expect(mock.preview.mock.calls[0]?.[0].password).not.toBe(input.password);
  mock.change
    .mockRejectedValueOnce({ code: 503 })
    .mockResolvedValueOnce({ id: 88 });
  wrapper.getComponent({ name: 'Summary' }).vm.$emit('confirm');
  await flushPromises();
  wrapper.getComponent({ name: 'Summary' }).vm.$emit('confirm');
  await flushPromises();
  expect(mock.change.mock.calls[0]).toEqual(mock.change.mock.calls[1]);
  expect(Object.keys(mock.change.mock.calls[0]?.[0]).sort()).toEqual([
    'action',
    'id',
    'requestKey',
    'ticket',
  ]);
  expect(wrapper.emitted('saved')).toEqual([[88]]);
  wrapper.unmount();
});

// 失权发生时不可继续显示受限预览。
it('预览失权通知外层撤销管理入口', async () => {
  const wrapper = mount(AccountFlow, { props: { action: 'CREATE' } });
  mock.preview.mockRejectedValueOnce({ code: 403 });
  wrapper.getComponent({ name: 'Editor' }).vm.$emit('preview', draft());
  await flushPromises();
  expect(wrapper.emitted('denied')).toEqual([[403]]);
  expect(wrapper.text()).not.toContain('reviewing');
  wrapper.unmount();
});

// 同一表单校验拒绝时不发出请求。
it('登录名首尾空白不自动改写后提交', async () => {
  const wrapper = mount(AccountFlow, { props: { action: 'CREATE' } });
  wrapper
    .getComponent({ name: 'Editor' })
    .vm.$emit('preview', { ...draft(), username: ' a ' });
  await flushPromises();
  expect(mock.preview).not.toHaveBeenCalled();
  expect(wrapper.text()).toContain('hcm.account.invalid.username');
  wrapper.unmount();
});
