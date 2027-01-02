// 头像菜单里的「AI 工具」入口，和飞书解绑互不影响。
import { defineComponent, h } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { forgetTools } from '#/stores/agent/tools';

import { useSelfMenus } from '../shell/use-self-menus';

const api = vi.hoisted(() => ({ app: vi.fn(), list: vi.fn() }));
const push = vi.hoisted(() => vi.fn());
// 只看菜单，登录、语言和接口都换成替身。
vi.mock('#/locales', () => import('#/stores/feishu/__tests__/words'));
vi.mock('@vben/icons', () => ({
  LockKeyhole: {},
  SquareTerminal: {},
  UserRoundPen: {},
}));
vi.mock('#/api/composables/agent', () => ({
  agentAccess: { ListAgentTokens: api.list },
}));
vi.mock('#/api/composables/feishu', () => ({ readFeishuApp: api.app }));
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }));
// 与外框用同一组菜单，这里换成普通按钮。
const Frame = defineComponent(() => {
  const items = useSelfMenus(() => {});
  return () =>
    h(
      'div',
      items.value.map((item) =>
        h('button', { onClick: item.handler }, item.text),
      ),
    );
});

// 每条都从没有入口开始。
let view: ReturnType<typeof mount>;
beforeEach(() => {
  vi.resetAllMocks();
  forgetTools();
  api.app.mockResolvedValue('app-1');
});
afterEach(() => view.unmount());

/** 显示外框，返回头像菜单里的文字。 */
async function menus() {
  view = mount(Frame);
  await flushPromises();
  return view.findAll('button').map((item) => item.text());
}

// 没登录过电脑的人，也要能看到怎么开始。
it('开启时显示，点了打开「AI 工具」页', async () => {
  api.list.mockResolvedValue({ enabled: true });
  expect(await menus()).toEqual(['AI 工具', '修改密码', '解除飞书绑定']);
  await view.get('button').trigger('click');
  expect(push).toHaveBeenCalledWith('/app/ai-tools');
});

// 关了以后仍要能撤销。
it('关闭后还有有效的登录时显示，没有时不显示', async () => {
  api.list.mockResolvedValue({ items: [{ status: 'ACTIVE' }] });
  expect(await menus()).toContain('AI 工具');
  view.unmount();
  api.list.mockResolvedValue({ items: [{ status: 'REVOKED' }] });
  expect(await menus()).toEqual(['修改密码', '解除飞书绑定']);
});

// 清单读不到时，别的菜单照常。
it('查询失败时不显示，也不影响别的菜单', async () => {
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  api.list.mockRejectedValue({ code: 503, message: 'BCDF' });
  expect(await menus()).toEqual(['修改密码', '解除飞书绑定']);
  expect(JSON.stringify(log.mock.calls)).not.toContain('BCDF');
  view.unmount();
  // 反过来，飞书查询失败也不影响这个入口。
  api.app.mockRejectedValue(new Error('offline'));
  api.list.mockResolvedValue({ enabled: true });
  expect(await menus()).toEqual(['AI 工具', '修改密码']);
});

// 慢的一边不能拖住另一边。
it('清单迟迟不返回时，别的菜单先显示', async () => {
  api.list.mockReturnValue(new Promise(() => {}));
  expect(await menus()).toEqual(['修改密码', '解除飞书绑定']);
});

it('换一个人登录时，先收起上一个人的入口', async () => {
  api.list.mockResolvedValue({ enabled: true });
  await menus();
  view.unmount();
  api.list.mockReturnValue(new Promise(() => {}));
  expect(await menus()).toEqual(['修改密码', '解除飞书绑定']);
});

// 改密码不看任何开关，谁都能改自己的。
it('总有「修改密码」，点了打开改密码页', async () => {
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  api.app.mockRejectedValue(new Error('offline'));
  api.list.mockRejectedValue(new Error('offline'));
  expect(await menus()).toEqual(['修改密码']);
  await view.get('button').trigger('click');
  expect(push).toHaveBeenCalledWith('/app/password');
  expect(log).toHaveBeenCalledTimes(2);
});
