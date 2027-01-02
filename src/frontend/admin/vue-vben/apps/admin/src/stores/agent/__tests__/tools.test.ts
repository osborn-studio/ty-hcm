// 头像菜单里的入口：开启时，或还有有效的登录时才显示。
import { beforeEach, expect, it, vi } from 'vitest';

import { forgetTools, loadTools, removeTool, toolsVisible } from '../tools';

const api = vi.hoisted(() => ({
  ListAgentTokens: vi.fn(),
  RemoveAgentToken: vi.fn(),
}));
vi.mock('#/api/composables/agent', () => ({ agentAccess: api }));

// 一台登录过的电脑，只有状态不同。
const row = (status: string) => ({ deviceName: '模拟电脑', id: '1', status });
beforeEach(() => {
  vi.resetAllMocks();
  forgetTools();
});

it.each([
  [true, [], true],
  [true, [row('REVOKED')], true],
  [false, [row('ACTIVE')], true],
  // 关闭而且没有有效的登录。
  [false, [], false],
  [false, [row('EXPIRED'), row('REVOKED'), row('INVALID')], false],
  // 服务器省掉空值时按没有处理。
  [undefined, undefined, false],
])('开启为 %j、清单为 %j 时，入口显示为 %s', async (enabled, items, shown) => {
  api.ListAgentTokens.mockResolvedValue({ enabled, items });
  await loadTools();
  expect(toolsVisible.value).toBe(shown);
});

// 读取失败时不能留着上一次的入口。
it('读取失败时不显示入口，错误交给调用方', async () => {
  api.ListAgentTokens.mockResolvedValueOnce({ enabled: true, items: [] });
  await loadTools();
  api.ListAgentTokens.mockRejectedValue({ code: 503 });
  await expect(loadTools()).rejects.toEqual({ code: 503 });
  expect(toolsVisible.value).toBe(false);
});

// 关闭以后撤销了最后一台，入口要跟着消失。
it('撤销后按返回的清单更新入口', async () => {
  api.ListAgentTokens.mockResolvedValue({ items: [row('ACTIVE')] });
  await loadTools();
  expect(toolsVisible.value).toBe(true);
  const left = { enabled: false, items: [row('REVOKED')] };
  api.RemoveAgentToken.mockResolvedValue(left);
  await expect(removeTool({ id: '1', requestKey: 'k' })).resolves.toBe(left);
  expect(toolsVisible.value).toBe(false);
});

// 入口跟着人走。
it('换一个人登录时先收起入口', async () => {
  api.ListAgentTokens.mockResolvedValue({ enabled: true });
  await loadTools();
  forgetTools();
  expect(toolsVisible.value).toBe(false);
});
