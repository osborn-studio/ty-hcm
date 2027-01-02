// 用户编辑页的重置密码：先说明后果再发，凭据只显示一次，关掉就没有。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import PasswordReset from '../password-reset.vue';

const api = vi.hoisted(() => ({ issue: vi.fn(), read: vi.fn() }));
// 文字用真实中文词条，接口换成替身。
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/api/composables/password', () => ({
  passwordResets: {
    IssuePasswordReset: api.issue,
    ReadPasswordReset: api.read,
  },
}));
// 弹窗直接画在原处，底部按钮也能点到。
vi.mock('ant-design-vue', async (load) => ({
  ...(await load<object>()),
  Modal: {
    props: ['open', 'keyboard'],
    template: `<section v-if="open" :data-escape="keyboard"><slot /><slot name="footer" /></section>`,
  },
}));

let view: ReturnType<typeof mount>;
beforeEach(() => {
  vi.resetAllMocks();
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  api.read.mockResolvedValue({ allowed: true, reason: '' });
});
afterEach(() => view.unmount());

/** 打开某个账号的编辑页，等服务器说能不能重置。 */
async function show() {
  view = mount(PasswordReset, { props: { status: 'NORMAL', userId: 12 } });
  await flushPromises();
}

/** 按文字点按钮。两个字的按钮中间会自动空一格，先去掉再比。 */
async function press(text: string) {
  const all = view.findAll('button');
  const found = all.find((row) =>
    row.text().replaceAll(' ', '').includes(text),
  );
  expect(found, text).toBeDefined();
  await found?.trigger('click');
  await flushPromises();
}

it('发之前说明后果，确认后才发', async () => {
  api.issue.mockResolvedValue({
    credential: 'ABCDEFGHJKLMNPQRSTUVWXYZ23',
    expiresAt: '2027-01-03T02:30:00Z',
    username: 'sample',
  });
  await show();
  await press('重置密码');
  expect(view.text()).toContain('旧密码马上失效');
  expect(view.text()).toContain('飞书里也暂时进不来');
  expect(api.issue).not.toHaveBeenCalled();
  await press('已当面核对，发凭据');
  expect(api.issue).toHaveBeenCalledOnce();
  expect(api.issue).toHaveBeenCalledWith({ userId: 12 });
  // 凭据分段显示，方便手抄。有效期写到分。
  const text = view.text();
  expect(text).toContain('ABCD-EFGH-JKLM-NPQR-STUV-WXYZ-23');
  expect(text).toContain('sample');
  expect(text).toMatch(/2027-01-0\d \d\d:30/);
  expect(text).not.toContain('T02:30');
  expect(text).toContain('凭据只显示这一次');
});

it('关掉以后不能再看到凭据', async () => {
  api.issue.mockResolvedValue({ credential: 'ABCDEFGH', username: 'sample' });
  await show();
  await press('重置密码');
  await press('已当面核对，发凭据');
  await press('关闭');
  await press('重置密码');
  expect(view.text()).not.toContain('ABCD');
  expect(api.issue).toHaveBeenCalledOnce();
});

// 能不能重置只听服务器的。不能时没有按钮，写明原因和怎么办。
it.each([
  [
    'PASSWORD_RESET_ADMIN',
    '对方也是系统管理员，不能由一个人重置。请对方用飞书登录',
  ],
  ['PASSWORD_RESET_SELF', '请在头像菜单里点「修改密码」'],
  ['PASSWORD_RESET_DISABLED', '账号已停用'],
  ['PASSWORD_RESET_DEPARTED', '这个人已经离职'],
])('%s 时没有按钮，写明原因', async (reason, text) => {
  api.read.mockResolvedValue({ allowed: false, reason });
  await show();
  expect(api.read).toHaveBeenCalledWith({ userId: 12 });
  expect(view.find('button').exists()).toBe(false);
  expect(view.text()).toContain(text);
});

// 没有用户管理权限，或者还没激活的账号。
it.each(['ACCOUNT_FORBIDDEN', 'ACCOUNT_NOT_FOUND'])(
  '%s 时整块不显示',
  async (reason) => {
    api.read.mockRejectedValue({ code: 403, reason });
    await show();
    expect(view.text()).toBe('');
  },
);

it('没有读到时不给按钮，可以重新读取', async () => {
  api.read.mockRejectedValueOnce({ code: 'ERR_NETWORK' });
  await show();
  expect(view.text()).toContain('没有读到能不能重置密码');
  expect(view.text()).not.toContain('当面核对');
  await press('重新读取');
  await press('重置密码');
  expect(view.text()).toContain('请先当面核对是本人');
});

it('账号停用或启用以后重新读取', async () => {
  await show();
  api.read.mockResolvedValue({
    allowed: false,
    reason: 'PASSWORD_RESET_DISABLED',
  });
  await view.setProps({ status: 'DISABLED' });
  await flushPromises();
  expect(view.find('button').exists()).toBe(false);
});

// 打开页面以后，对方才成为管理员。
it('发的时候被拒绝，关掉以后按钮也没有了', async () => {
  const reason = 'PASSWORD_RESET_ADMIN';
  api.issue.mockRejectedValue({ code: 409, reason });
  await show();
  await press('重置密码');
  api.read.mockResolvedValue({ allowed: false, reason });
  await press('已当面核对，发凭据');
  expect(view.get('[role="alert"]').text()).toContain('请对方用飞书登录');
  await press('取消');
  expect(view.find('button').exists()).toBe(false);
});

it.each([
  [{ code: 409, reason: 'PASSWORD_RESET_DEPARTED' }, '这个人已经离职'],
  [{ code: 403, reason: 'ACCOUNT_FORBIDDEN' }, '你没有用户管理权限'],
  [{ code: 'ERR_NETWORK' }, '请重新发一张，旧的会失效'],
])('没有发出时说明原因 %o', async (error, text) => {
  api.issue.mockRejectedValue(error);
  await show();
  await press('重置密码');
  await press('已当面核对，发凭据');
  expect(view.get('[role="alert"]').text()).toContain(text);
});

// 关掉就不知道发出去没有，凭据也没人看到。
it('正在发时按 Esc 不能关闭，发完可以', async () => {
  let answer = (_: object) => {};
  api.issue.mockReturnValue(new Promise((done) => (answer = done)));
  await show();
  await press('重置密码');
  await press('已当面核对，发凭据');
  expect(view.get('section').attributes('data-escape')).toBe('false');
  answer({ credential: 'ABCDEFGH', username: 'sample' });
  await flushPromises();
  expect(view.get('section').attributes('data-escape')).toBe('true');
});
