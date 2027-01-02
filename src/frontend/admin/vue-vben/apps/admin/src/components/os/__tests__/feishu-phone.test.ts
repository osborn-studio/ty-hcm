// 飞书手机里：标题和返回交给飞书标题栏，页面不再重复，读屏仍读得到标题。
import { mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { barTitle } from '../../../stores/feishu/phone';
import OsPage from '../os-page.vue';

const phone = 'Mozilla/5.0 (Linux; Android 14) Mobile Safari/537.36 Lark/7.2.0';

/** 换浏览器标识和窗口宽度。 */
function device(agent: string, narrow: boolean) {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(agent);
  vi.stubGlobal('matchMedia', () => ({
    addEventListener: () => {},
    matches: narrow,
    removeEventListener: () => {},
  }));
}

beforeEach(() => {
  barTitle.value = '我的待办';
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it('标题与飞书标题栏相同时只给读屏，说明照常显示', async () => {
  device(phone, true);
  const view = mount(OsPage, {
    props: { description: '共 3 件', title: '我的待办' },
  });
  await view.vm.$nextTick();
  expect(view.get('h1').classes()).toContain('os-page-heard');
  expect(view.get('p').text()).toBe('共 3 件');
});

it('标题是这一页自己的话时照常显示', async () => {
  device(phone, true);
  const view = mount(OsPage, { props: { title: '5 件事等你' } });
  await view.vm.$nextTick();
  expect(view.get('h1').classes()).not.toContain('os-page-heard');
});

it('返回交给飞书标题栏，页面不再放返回按钮', async () => {
  device(phone, true);
  const view = mount(OsPage, { props: { back: '返回清单', title: '张某' } });
  await view.vm.$nextTick();
  expect(view.find('.os-page-back').exists()).toBe(false);
});

it.each([
  ['电脑版飞书', phone, false],
  ['普通手机浏览器', 'Mozilla/5.0 (Linux; Android 14) Mobile', true],
])('%s里标题和返回都照常显示', async (_, agent, narrow) => {
  device(agent, narrow);
  const view = mount(OsPage, { props: { back: '清单', title: '我的待办' } });
  await view.vm.$nextTick();
  expect(view.get('h1').classes()).not.toContain('os-page-heard');
  expect(view.find('.os-page-back').exists()).toBe(true);
});
