// 飞书手机客户端的共用部分：两部手机、打开方式，以及每一屏都要过的手机检查。
import type { Locator, Page } from '@playwright/test';

import type { Phone } from './device';
import type { Live } from './live';

import { Buffer } from 'node:buffer';
import { join } from 'node:path';
import process from 'node:process';

import { expect } from '@playwright/test';

import { syntheticImage } from '../personnel/applicant';
import { fits, settled } from './device';
import { byFeishu, test } from './live';

// 标识按飞书客户端的写法，都含 Lark。真实标识要在真机上核实。
export const phones: Record<'android' | 'iphone', Phone> = {
  android: {
    agent:
      'Mozilla/5.0 (Linux; Android 14; V2309A) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/120.0.0.0 Mobile Safari/537.36 Lark/7.20.0 LarkLocale/zh_CN',
    viewport: { height: 812, width: 375 },
  },
  iphone: {
    agent:
      'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Lark/7.20.0 LarkLocale/zh_CN',
    viewport: { height: 844, width: 390 },
  },
};
export type Kind = keyof typeof phones;

/** 同一条用例在苹果和安卓两部手机上各跑一遍。 */
export function eachPhone(
  title: string,
  body: (live: Live, kind: Kind) => Promise<void>,
) {
  for (const kind of Object.keys(phones) as Kind[]) {
    const { height, width } = phones[kind].viewport;
    test(`${kind} ${width}×${height} ${title}`, ({ live }) => body(live, kind));
  }
}

/** 绑好的人从飞书工作台点开应用。 */
export function openApp(live: Live, kind: Kind, user: string) {
  return byFeishu(live, {
    client: true,
    phone: phones[kind],
    size: 'mobile',
    user,
  });
}

/** 看得见但不合手的：点不准的、点一下会放大页面的、被旁边按钮挤窄的提示。 */
function awkward(page: Page) {
  return page.evaluate(() => {
    const seen = (item: Element) =>
      item.getClientRects().length > 0 &&
      getComputedStyle(item).visibility !== 'hidden';
    const name = (item: Element) =>
      (item.textContent || item.getAttribute('aria-label') || item.id).trim();
    const all = (query: string) =>
      [...document.querySelectorAll(query)].filter((item) => seen(item));
    // 复选框和选择框里的原生框很小，实际点的是外面那一层。
    const wrapped =
      '.ant-select, .ant-picker, .ant-input-affix-wrapper, .ant-checkbox, .ant-radio';
    const small = all('button, [role=tab], .ant-select-selector, input')
      .filter((item) => item.tagName !== 'INPUT' || !item.closest(wrapped))
      .filter((item) => item.getBoundingClientRect().height < 43.5)
      .map((item) => `太矮 ${name(item)}`);
    // 勾选框里没有字，不看字号。
    const tiny = all('input:not([type=checkbox], [type=radio]), textarea')
      .filter((item) => Number.parseFloat(getComputedStyle(item).fontSize) < 16)
      .map((item) => `字太小 ${name(item)}`);
    const thin = all('.os-notice-text')
      .filter((item) => item.getBoundingClientRect().width < 180)
      .map((item) => `提示太窄 ${name(item)}`);
    return [...small, ...tiny, ...thin];
  });
}

/** 一步走完：没有横向滚动，控件够大，输入框不会让苹果手机放大页面，再留一张图。 */
export async function step(page: Page, kind: Kind, name: string) {
  await page
    .getByText('登录成功', { exact: true })
    .waitFor({ state: 'hidden' });
  // 刚打开时盖在上面的启动画面也要退完。
  await page.locator('#__app-loading__').waitFor({ state: 'detached' });
  await settled(page);
  // 先留图，检查没过时才看得到是哪一屏。
  const folder = process.env.FEISHU_SHOTS;
  if (folder)
    await page.screenshot({ path: join(folder, `${kind}-${name}.png`) });
  // 开着弹层时只有最上面这一层用得到。盖在下面的分段按钮本来就自己横向滑，不算出界。
  const layers = ':is([role=dialog], .ant-popover)';
  const covered = await page.locator('[role=dialog]:visible').count();
  await fits(page, covered ? layers : 'body');
  expect(await awkward(page), name).toEqual([]);
}

/** 飞书标题栏显示网页标题，页面里看不到同样的大标题。 */
export async function titled(page: Page, title: string) {
  await expect(page).toHaveTitle(title);
  const heading = page.getByRole('heading', {
    exact: true,
    level: 1,
    name: title,
  });
  // 读屏仍读得到，眼睛看不到。
  for (const item of await heading.all()) {
    const box = await item.boundingBox();
    expect(
      box ? box.width * box.height : 0,
      '页面里又写了一遍标题',
    ).toBeLessThan(5);
  }
}

/** 完整露在屏幕里，中心点按下去就是它自己。 */
export async function reachable(target: Locator) {
  await expect(target).toBeInViewport({ ratio: 1 });
  const free = await target.evaluate((item) => {
    const { height, width, x, y } = item.getBoundingClientRect();
    return item.contains(
      document.elementFromPoint(x + width / 2, y + height / 2),
    );
  });
  expect(free, '按钮被别的东西盖住').toBe(true);
}

/** 安卓返回键和苹果侧滑，在网页里都是回到上一条历史。 */
export async function goBack(page: Page) {
  await page.evaluate(() => window.history.back());
  await page.waitForTimeout(400);
}

/** 切到别的应用再回来。本机浏览器不会真的切走，只改可见状态并发出同样的事件。 */
export async function away(page: Page, hidden: boolean) {
  await page.evaluate((value) => {
    const state = value ? 'hidden' : 'visible';
    for (const [key, now] of Object.entries({
      hidden: value,
      visibilityState: state,
    }))
      Object.defineProperty(document, key, { configurable: true, value: now });
    document.dispatchEvent(new Event('visibilitychange'));
  }, hidden);
}

/** 相机或相册交回来的一张照片，由页面现画，不用真实文件。 */
export async function snapshot(page: Page, slot: string, name: string) {
  const data = await syntheticImage(page, slot);
  return { buffer: Buffer.from(data, 'base64'), mimeType: 'image/png', name };
}
