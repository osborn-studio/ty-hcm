// 在飞书手机里，返回键和侧滑先关掉打开着的那一层，没有时才回上一页。
import type { Router } from 'vue-router';

import { createApp, defineComponent, h, nextTick, ref } from 'vue';
import { createRouter, createWebHashHistory, RouterView } from 'vue-router';

import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { isFeishuPhone } from '../../stores/feishu/phone';
import { bindBack, layeredHistory, useBackLayer } from '../back';
import { fakeHistory, rest } from './fake-history';

const phone =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile Lark/7.2.0';
let browser: ReturnType<typeof fakeHistory>;
let router: Router;
let stop: () => void;
let unmount: () => void;

const opened = ref(false); // 列表页里的详情
const closing = vi.fn(() => {
  opened.value = false;
}); // 详情自己的返回

// 一个列表页，里面可以打开详情；另一个普通页。
const List = defineComponent(() => {
  useBackLayer(() => opened.value, closing);
  return () => h('p', opened.value ? '详情' : '列表');
});
const Other = defineComponent(() => () => h('p', '另一页'));

/** 放一个弹窗，点关闭按钮时按 allow 决定关不关。 */
function dialog(allow: () => boolean = () => true) {
  const box = document.createElement('div');
  box.setAttribute('role', 'dialog');
  box.innerHTML = '<button><svg class="lucide lucide-x"></svg></button>';
  box.querySelector('button')?.addEventListener('click', () => {
    if (allow()) box.remove();
  });
  document.body.append(box);
  return box;
}

/** 按一次返回键。 */
async function back() {
  window.history.back();
  await rest();
}

beforeEach(async () => {
  document.body.innerHTML = '<div id="app"></div>';
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(phone);
  vi.stubGlobal('matchMedia', () => ({ matches: true }));
  browser = fakeHistory();
  opened.value = false;
  closing.mockClear();
  // 与正式启动的顺序一样：先接管返回，再建路由。
  router = createRouter({
    history: layeredHistory(() => createWebHashHistory()),
    routes: [
      { component: List, path: '/app/list' },
      { component: Other, path: '/app/other' },
    ],
  });
  stop = bindBack(router, isFeishuPhone);
  const app = createApp(RouterView);
  app.use(router);
  app.mount('#app');
  unmount = () => app.unmount();
  await router.isReady();
  await rest();
});

afterEach(() => {
  unmount();
  stop();
  router.options.history.destroy();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it('打开详情后按返回只关详情，地址不变，也不退出应用', async () => {
  opened.value = true;
  await rest();
  await back();
  expect(closing).toHaveBeenCalledOnce();
  expect([opened.value, browser.hash(), browser.exits()]).toEqual([
    false,
    '#/app/list',
    0,
  ]);
  // 没有打开的层时，再按才离开。
  await back();
  expect(browser.exits()).toBe(1);
});

it('弹窗盖在详情上时，一次返回关一层', async () => {
  opened.value = true;
  await rest();
  const box = dialog();
  await rest();
  await back();
  expect([box.isConnected, opened.value]).toEqual([false, true]);
  await back();
  expect([opened.value, browser.exits()]).toEqual([false, 0]);
});

it('弹窗里的照片放大后，返回先缩小照片', async () => {
  const box = dialog();
  // 放大的照片自己带标记，按退出键缩小。
  const photo = document.createElement('figure');
  photo.dataset.backLayer = '';
  photo.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') delete photo.dataset.backLayer;
  });
  box.append(photo);
  await rest();
  await back();
  expect([box.isConnected, photo.dataset.backLayer]).toEqual([true, undefined]);
  await back();
  expect([box.isConnected, browser.exits()]).toEqual([false, 0]);
});

it('有没保存的内容不让关时，这一层还在，再按仍然有效', async () => {
  let dirty = true;
  const box = dialog(() => !dirty);
  await rest();
  await back();
  await back();
  expect([box.isConnected, browser.exits()]).toEqual([true, 0]);
  dirty = false;
  await back();
  expect([box.isConnected, browser.exits()]).toEqual([false, 0]);
});

it('提醒框打开时按返回，先收起提醒框', async () => {
  const box = dialog();
  const ask = document.createElement('div');
  ask.setAttribute('role', 'alertdialog');
  ask.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') ask.remove();
  });
  box.append(ask);
  await rest();
  await back();
  expect([ask.isConnected, box.isConnected]).toEqual([false, true]);
});

it('用关闭按钮关掉后，返回不用多按一次', async () => {
  const box = dialog();
  await rest();
  box.querySelector('button')?.click();
  await rest();
  await back();
  expect(browser.exits()).toBe(1);
});

it('从弹窗里去了别的页面，一次返回就回到原来那页', async () => {
  const box = dialog();
  await rest();
  box.remove();
  await router.push('/app/other');
  await rest();
  await back();
  expect(router.currentRoute.value.path).toBe('/app/list');
  expect(browser.hash()).toBe('#/app/list');
  await back();
  expect(browser.exits()).toBe(1);
});

it('弹窗开着时地址换了，关掉后地址仍是新的', async () => {
  const box = dialog();
  await rest();
  await router.replace('/app/list?tab=mine');
  await rest();
  box.remove();
  await rest();
  expect(browser.hash()).toBe('#/app/list?tab=mine');
  expect(router.currentRoute.value.query.tab).toBe('mine');
});

it('页面不让离开时留在原页，返回仍然有效', async () => {
  await router.push('/app/other');
  const leave = vi.fn(() => false);
  const remove = router.beforeEach(leave);
  await back();
  expect(leave).toHaveBeenCalledOnce();
  expect([router.currentRoute.value.path, browser.hash()]).toEqual([
    '/app/other',
    '#/app/other',
  ]);
  remove();
  await back();
  expect(router.currentRoute.value.path).toBe('/app/list');
});

it('离开前弹出提醒，选留下后还在原页，选离开后回到上一页', async () => {
  await router.push('/app/other');
  await rest();
  let answer: (allow: boolean) => void = () => {};
  let box: HTMLElement;
  // 与填写页相同：先弹出提醒，等本人决定。
  const remove = router.beforeEach(() => {
    box = dialog();
    return new Promise<boolean>((resolve) => {
      answer = resolve;
    });
  });
  const choose = async (allow: boolean) => {
    box.remove();
    answer(allow);
    await rest();
  };
  await back();
  await choose(false);
  expect([browser.hash(), browser.exits()]).toEqual(['#/app/other', 0]);
  await back();
  await choose(true);
  remove();
  expect([router.currentRoute.value.path, browser.hash()]).toEqual([
    '/app/list',
    '#/app/list',
  ]);
});

it('切到后台时页面被遮住，不当成关掉了弹窗', async () => {
  const box = dialog();
  await rest();
  const before = browser.index();
  Object.defineProperty(document, 'hidden', {
    configurable: true,
    value: true,
  });
  box.style.display = 'none';
  await rest();
  Reflect.deleteProperty(document, 'hidden');
  expect(browser.index()).toBe(before);
});

it('普通浏览器和电脑上不多记历史', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: false }));
  const before = browser.length();
  dialog();
  opened.value = true;
  await nextTick();
  await rest();
  expect(browser.length()).toBe(before);
});
