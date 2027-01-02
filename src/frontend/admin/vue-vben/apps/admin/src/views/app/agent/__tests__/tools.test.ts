// 「AI 工具」页：怎么开始、登录过的电脑、撤销。
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { notification } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { toolsVisible } from '#/stores/agent/tools';

import ToolsPage from '../tools.vue';

const api = vi.hoisted(() => ({
  ListAgentTokens: vi.fn(),
  RemoveAgentToken: vi.fn(),
}));
// 用真实的中文词条核对，接口换成替身。
vi.mock('@vben/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('#/api/composables/agent', () => ({ agentAccess: api }));
vi.mock('@vben/common-ui', () => ({ Page: { template: '<i><slot /></i>' } }));

const at = (day: number) => new Date(2027, 0, day, 9, 5).toISOString();
// 虚构的两台电脑，一台有效，一台已撤销。
const first = {
  book: '模拟一账套',
  channel: 'cli',
  createdAt: at(1),
  deviceName: '模拟电脑甲',
  expiresAt: at(31),
  id: '9007199254740997', // 超出安全整数，不能转成数字
  lastUsedAt: at(2),
  scopes: ['profile:self', 'org:read'],
  status: 'ACTIVE',
};
const second = {
  ...first,
  book: '',
  deviceName: '模拟电脑乙',
  id: '2',
  lastUsedAt: '',
  status: 'REVOKED',
};
const body = new DOMWrapper(document.body); // 弹窗在页面最外层
let view: ReturnType<typeof mount>;
let done = vi.spyOn(notification, 'success');

beforeEach(() => {
  vi.resetAllMocks();
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  done = vi.spyOn(notification, 'success').mockImplementation(() => {});
  api.ListAgentTokens.mockResolvedValue({
    enabled: true,
    items: [first, second],
  });
});
afterEach(() => view.unmount());

/** 打开页面。 */
async function show() {
  view = mount(ToolsPage, { attachTo: document.body });
  await flushPromises();
  return view;
}
/** 在整个页面里按文字找按钮，包括弹窗。 */
function button(text: string) {
  return body
    .findAll('button')
    .find((item) => item.text().replaceAll(' ', '') === text);
}
/** 弹窗里的确认按钮。 */
const confirm = () => body.get('.ant-modal-footer .ant-btn-primary');
/** 打开撤销弹窗并确认。 */
async function revoke() {
  await button('撤销')?.trigger('click');
  await flushPromises();
  await confirm().trigger('click');
  await flushPromises();
}

// 仓库公开，页面上不写网址。
it('写清怎么开始和内容会发给谁，不写真实网址', async () => {
  await show();
  const text = view.text();
  expect(text).toContain('oshrm login');
  expect(text).toContain('AI 工具读取的内容会发送给该工具的模型提供商');
  expect(text).toContain('系统管理员');
  expect(text).not.toMatch(/https?:|www\./);
});

// 认一台电脑靠名字和时间，不显示编号。
it('每台电脑显示能读哪几项、账套、到期、最后使用和状态', async () => {
  await show();
  const [one, two] = view.findAll('li[data-device]');
  for (const part of [
    '模拟电脑甲',
    '对方自报',
    '本人资料、组织',
    '模拟一账套',
    '2027-01-31 09:05',
    '2027-01-02 09:05',
    '有效',
  ])
    expect(one?.text()).toContain(part);
  // 没用过、没选账套也要写明。
  expect(two?.text()).toContain('还没用过');
  expect(two?.text()).toContain('没有选');
  // 只有有效的能撤销。
  expect(one?.find('button').exists()).toBe(true);
  expect(two?.find('button').exists()).toBe(false);
});

it('没有登录过时说明，没有开启时仍能看和撤销', async () => {
  api.ListAgentTokens.mockResolvedValueOnce({ enabled: true });
  await show();
  expect(view.text()).toContain('还没有登录过的电脑');
  expect(view.text()).not.toContain('没有开启');
  view.unmount();
  // 已经关闭，还有一台有效。
  api.ListAgentTokens.mockResolvedValue({ enabled: false, items: [first] });
  await show();
  expect(view.text()).toContain('AI 工具现在没有开启');
  expect(button('撤销')).toBeDefined();
});

it('撤销要先确认，确认前不提交', async () => {
  await show();
  await button('撤销')?.trigger('click');
  await flushPromises();
  expect(body.get('.ant-modal').text()).toContain('撤销后马上生效');
  expect(body.get('.ant-modal').text()).toContain('模拟电脑甲');
  // 本人撤销不用填原因。
  expect(body.find('.ant-modal textarea').exists()).toBe(false);
  await button('取消')?.trigger('click');
  expect(api.RemoveAgentToken).not.toHaveBeenCalled();
});

it('撤销后按服务器返回的清单马上更新', async () => {
  const left = { ...first, status: 'REVOKED' };
  api.RemoveAgentToken.mockResolvedValue({ enabled: false, items: [left] });
  await show();
  await revoke();
  expect(api.RemoveAgentToken).toHaveBeenCalledWith({
    id: first.id,
    requestKey: expect.stringMatching(/^[\da-f-]{36}$/),
  });
  // 不用再读一次，头像菜单的入口也跟着更新。
  expect(api.ListAgentTokens).toHaveBeenCalledOnce();
  expect(view.get('li[data-device]').text()).toContain('已撤销');
  expect(toolsVisible.value).toBe(false);
  expect(done).toHaveBeenCalledOnce();
});

// 连点和断网重试，都只能算一次。
it('重复点只撤销一次，失败后用同一个编号重试', async () => {
  let fail: (error?: object) => void = () => {};
  api.RemoveAgentToken.mockReturnValueOnce(
    new Promise((_resolve, reject) => {
      fail = reject;
    }),
  );
  await show();
  await revoke();
  await confirm().trigger('click');
  expect(api.RemoveAgentToken).toHaveBeenCalledOnce();
  fail();
  await flushPromises();
  // 留在弹窗里说明原因。
  expect(body.get('.ant-modal [role="alert"]').text()).toContain('连不上系统');
  api.RemoveAgentToken.mockResolvedValue({ enabled: true, items: [] });
  await confirm().trigger('click');
  await flushPromises();
  const [before, after] = api.RemoveAgentToken.mock.calls;
  expect(after).toEqual(before);
});

// 可能在别处已经撤销并清理。
it('找不到这条登录时，改为重新读取', async () => {
  api.RemoveAgentToken.mockRejectedValue({
    code: 404,
    reason: 'AGENT_TOKEN_NOT_FOUND',
  });
  await show();
  await revoke();
  api.ListAgentTokens.mockResolvedValue({ enabled: true, items: [second] });
  await button('重新读取')?.trigger('click');
  await flushPromises();
  expect(api.RemoveAgentToken).toHaveBeenCalledOnce();
  expect(view.findAll('li[data-device]')).toHaveLength(1);
});

// 没读到和没有是两回事。
it('读取失败时说明并可以重新读取，不显示成没有', async () => {
  api.ListAgentTokens.mockRejectedValueOnce({ code: 503 });
  await show();
  expect(view.get('[role="alert"]').text()).toContain('系统暂时不能用');
  expect(view.text()).not.toContain('还没有登录过的电脑');
  await button('重新读取')?.trigger('click');
  await flushPromises();
  expect(view.findAll('li[data-device]')).toHaveLength(2);
});
