// 用户管理里的 AI 工具登录：管理员看几台、最后什么时候用过，填原因后撤销。
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { notification } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import AgentTokens from '../agent-tokens.vue';

const api = vi.hoisted(() => ({
  ListUserAgentTokens: vi.fn(),
  RevokeUserAgentToken: vi.fn(),
}));
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/api/composables/agent', () => ({ agentAdmin: api }));

const at = (day: number) => new Date(2027, 0, day, 9, 5).toISOString();
// 两台有效，一台已到期，都是虚构的。
const row = {
  book: '',
  channel: 'mcp',
  createdAt: at(1),
  deviceName: '模拟电脑甲',
  expiresAt: at(31),
  id: '9007199254740997',
  lastUsedAt: at(3),
  scopes: ['profile:self'],
  status: 'ACTIVE',
};
// 两台有效，一台到期。
const items = [
  row,
  { ...row, deviceName: '模拟电脑乙', id: '2', lastUsedAt: at(8) },
  { ...row, deviceName: '模拟电脑丙', id: '3', status: 'EXPIRED' },
];
const body = new DOMWrapper(document.body); // 弹窗在页面最外层
let view: ReturnType<typeof mount>;

beforeEach(() => {
  vi.resetAllMocks();
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  vi.spyOn(notification, 'success').mockImplementation(() => {});
  api.ListUserAgentTokens.mockResolvedValue({ enabled: true, items });
});
afterEach(() => view.unmount());

/** 打开一个账号的编辑页。 */
async function show() {
  view = mount(AgentTokens, {
    attachTo: document.body,
    props: { userId: 7 },
  });
  await flushPromises();
}
/** 按文字找按钮，包括弹窗里的。 */
function button(text: string) {
  return body
    .findAll('button')
    .find((item) => item.text().replaceAll(' ', '') === text);
}
/** 弹窗里的确认按钮。 */
const confirm = () => body.get('.ant-modal-footer .ant-btn-primary');
/** 打开第一台的撤销弹窗并填原因。 */
async function fill(reason: string) {
  await button('撤销')?.trigger('click');
  await flushPromises();
  await body.get('.ant-modal textarea').setValue(reason);
}

// 先给总数和最近一次使用。
it('显示有效几台、最后什么时候用过和每一台', async () => {
  await show();
  expect(api.ListUserAgentTokens).toHaveBeenCalledWith({ userId: 7 });
  expect(view.text()).toContain('2 台有效');
  expect(view.text()).toContain('最后使用 2027-01-08 09:05');
  expect(view.findAll('li[data-device]')).toHaveLength(3);
});

// 没有登录过也要说一声，免得以为没读到。
it('没有登录过时只说明', async () => {
  api.ListUserAgentTokens.mockResolvedValue({ enabled: true });
  await show();
  expect(view.text()).toContain('没有登录过的电脑');
  expect(button('撤销')).toBeUndefined();
});

it.each([
  [{ code: 403, reason: 'ACCOUNT_FORBIDDEN' }],
  // 权限中间件拒绝时原因码不同。
  [{ code: 403, reason: 'FORBIDDEN' }],
])('返回 %j 时整块不显示', async (error) => {
  api.ListUserAgentTokens.mockRejectedValue(error);
  await show();
  expect(view.text()).toBe('');
});

// 没有启用过这项功能的公司，用户管理不多出一块。
it('没有开启而且没有记录时整块不显示，有记录时照样显示', async () => {
  api.ListUserAgentTokens.mockResolvedValueOnce({ enabled: false, items: [] });
  await show();
  expect(view.text()).toBe('');
  view.unmount();
  api.ListUserAgentTokens.mockResolvedValue({ enabled: false, items });
  await show();
  expect(view.text()).toContain('2 台有效');
});

// 原因要留在记录里，不能空着。
it('没有填原因不能撤销，空格不算', async () => {
  await show();
  await fill('   ');
  expect(confirm().attributes('disabled')).toBeDefined();
  await confirm().trigger('click');
  expect(api.RevokeUserAgentToken).not.toHaveBeenCalled();
});

// 清单以服务器返回的为准，不另外再读。
it('带账号、编号和原因撤销，按返回的清单更新', async () => {
  const left = items.map((item) => ({ ...item, status: 'REVOKED' }));
  api.RevokeUserAgentToken.mockResolvedValue({ enabled: true, items: left });
  await show();
  await fill(' 电脑丢了 ');
  await confirm().trigger('click');
  await flushPromises();
  // 编号只用来防止重复提交。
  expect(api.RevokeUserAgentToken).toHaveBeenCalledWith({
    id: row.id,
    reason: '电脑丢了',
    requestKey: expect.stringMatching(/^[\da-f-]{36}$/),
    userId: 7,
  });
  expect(view.text()).toContain('0 台有效');
  expect(api.ListUserAgentTokens).toHaveBeenCalledOnce();
});

// 内容变了就是另一次提交。
it('失败时原因不丢，改了原因就换新的编号', async () => {
  api.RevokeUserAgentToken.mockRejectedValue({ code: 503 });
  await show();
  await fill('离职');
  await confirm().trigger('click');
  await flushPromises();
  expect(body.get('.ant-modal [role="alert"]').text()).toContain(
    '系统暂时不能用',
  );
  // 同样内容再试，编号不变。
  await confirm().trigger('click');
  await flushPromises();
  await body.get('.ant-modal textarea').setValue('离职，电脑已收回');
  await confirm().trigger('click');
  await flushPromises();
  const keys = api.RevokeUserAgentToken.mock.calls.map(
    ([sent]) => sent.requestKey,
  );
  expect(keys[1]).toBe(keys[0]);
  expect(keys[2]).not.toBe(keys[0]);
});

// 正常遇不到，遇到了也要走得出去。
it('编号和内容对不上时说明，再点就换新的编号', async () => {
  api.RevokeUserAgentToken.mockRejectedValue({
    code: 409,
    reason: 'AGENT_REQUEST_CONFLICT',
  });
  await show();
  await fill('离职');
  await confirm().trigger('click');
  await flushPromises();
  expect(body.get('.ant-modal [role="alert"]').text()).toContain('内容已变化');
  // 原因没有改，也要换新的编号。
  await confirm().trigger('click');
  await flushPromises();
  const [before, after] = api.RevokeUserAgentToken.mock.calls.map(
    ([sent]) => sent.requestKey,
  );
  expect(after).not.toBe(before);
});

// 没读到时不能显示成没有。
it('读取失败时说明并可以重新读取', async () => {
  api.ListUserAgentTokens.mockRejectedValueOnce(undefined);
  await show();
  expect(view.get('[role="alert"]').text()).toContain('连不上系统');
  await button('重新读取')?.trigger('click');
  await flushPromises();
  expect(view.text()).toContain('2 台有效');
});
