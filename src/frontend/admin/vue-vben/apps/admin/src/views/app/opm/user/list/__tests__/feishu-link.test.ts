// 用户管理里的飞书绑定状态和管理员解绑。
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import FeishuLink from '../feishu-link.vue';

const api = vi.hoisted(() => ({
  ReadFeishuLink: vi.fn(),
  UnbindFeishuLink: vi.fn(),
}));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/api/composables/feishu', () => ({ feishuLinks: api }));

// 虚构的绑定，编号用来防止解错。
const linked = {
  linkId: 31,
  linked: true,
  linkedAt: new Date(2027, 0, 1, 8, 30).toISOString(), // 按本机时区构造
};
const body = new DOMWrapper(document.body); // 弹窗在页面最外层
let view: ReturnType<typeof mount> | undefined;

beforeEach(() => {
  vi.clearAllMocks();
  api.ReadFeishuLink.mockResolvedValue(linked);
});
afterEach(() => view?.unmount());

/** 打开一个账号的编辑页。 */
async function show() {
  view = mount(FeishuLink, {
    attachTo: document.body,
    props: { userId: 7 },
  });
  await flushPromises();
  return view;
}
/** 按文字找按钮，忽略组件在两个汉字之间加的空格。 */
function button(text: string) {
  return body
    .findAll('button')
    .find((item) => item.text().replaceAll(' ', '') === text);
}
/** 打开弹窗并填原因。 */
async function fill(reason: string) {
  await button('解除绑定')?.trigger('click');
  await flushPromises();
  await body.get('textarea').setValue(reason);
}
/** 弹窗里的确认按钮。 */
function confirm() {
  return body.get('.ant-modal-footer .ant-btn-dangerous');
}

it('显示已绑定和绑定时间，不显示任何编号', async () => {
  const shown = await show();
  const text = shown.text();
  expect(api.ReadFeishuLink).toHaveBeenCalledWith({ userId: 7 });
  expect(text).toContain('已绑定飞书');
  expect(text).toContain('绑定时间 2027-01-01 08:30');
  expect(text).not.toContain('31');
});

// 多数账号是这种情况。
it('没有绑定时只说明状态，没有解绑按钮', async () => {
  api.ReadFeishuLink.mockResolvedValue({ linked: false });
  const shown = await show();
  expect(shown.text()).toContain('没有绑定飞书');
  expect(button('解除绑定')).toBeUndefined();
});

it.each(['ACCOUNT_FORBIDDEN', 'FEISHU_DISABLED'])(
  // 这两种情况管理员都做不了什么。
  '返回 %s 时整块不显示',
  async (reason) => {
    api.ReadFeishuLink.mockRejectedValue({ code: 403, reason });
    const shown = await show();
    expect(shown.text()).toBe('');
  },
);

// 第一次断网，第二次恢复。
it('读取失败时说明并可以重新读取', async () => {
  api.ReadFeishuLink.mockRejectedValueOnce(undefined);
  const shown = await show();
  expect(shown.get('[role="alert"]').text()).toContain('连不上系统');
  await button('重新读取')?.trigger('click');
  await flushPromises();
  expect(view?.text()).toContain('已绑定飞书');
});

// 原因要进业务记录，空格不算。
it('没有填原因不能解绑', async () => {
  await show();
  await fill('   ');
  expect(confirm().attributes('disabled')).toBeDefined();
  await confirm().trigger('click');
  expect(api.UnbindFeishuLink).not.toHaveBeenCalled();
});

// 编号用来确认解的是页面上看到的那一条。
it('带原因和看到的绑定编号解绑，完成后状态马上更新', async () => {
  api.UnbindFeishuLink.mockResolvedValue({ linked: false });
  await show();
  await fill(' 本人换了飞书账号 ');
  expect(body.text()).toContain('用飞书登录的页面会马上退出');
  await confirm().trigger('click');
  await flushPromises();
  expect(api.UnbindFeishuLink).toHaveBeenCalledWith({
    linkId: 31,
    reason: '本人换了飞书账号',
    userId: 7,
  });
  expect(view?.text()).toContain('没有绑定飞书');
});

// 第一次还没有返回时再点。
it('重复点击只解绑一次', async () => {
  let done: (value: object) => void = () => {};
  api.UnbindFeishuLink.mockReturnValue(
    new Promise((resolve) => {
      done = resolve;
    }),
  );
  // 连点两次。
  await show();
  await fill('离职');
  await confirm().trigger('click');
  await confirm().trigger('click');
  done({ linked: false });
  await flushPromises();
  expect(api.UnbindFeishuLink).toHaveBeenCalledOnce();
});

// 本人在这期间换绑了新的飞书。
it('绑定已变化时不解绑，要求重新读取', async () => {
  api.UnbindFeishuLink.mockRejectedValue({
    code: 409,
    reason: 'FEISHU_LINK_CHANGED',
  });
  await show();
  await fill('离职');
  await confirm().trigger('click');
  await flushPromises();
  expect(body.get('.ant-modal [role="alert"]').text()).toContain('绑定已变化');
  // 确认按钮换成重新读取，不能用旧编号再提交。
  api.ReadFeishuLink.mockResolvedValue({ ...linked, linkId: 32 });
  await button('重新读取')?.trigger('click');
  await flushPromises();
  expect(api.UnbindFeishuLink).toHaveBeenCalledOnce();
  expect(api.ReadFeishuLink).toHaveBeenCalledTimes(2);
});

// 不用重新写一遍原因。
it('其他失败留在弹窗里，原因不丢', async () => {
  api.UnbindFeishuLink.mockRejectedValue({ reason: 'PLAT_UNAVAILABLE' });
  await show();
  await fill('离职');
  await confirm().trigger('click');
  await flushPromises();
  expect(body.get('.ant-modal [role="alert"]').text()).toContain(
    '系统暂时不能用',
  );
  expect((body.get('textarea').element as HTMLTextAreaElement).value).toBe(
    '离职',
  );
});
