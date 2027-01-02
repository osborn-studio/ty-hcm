// 顶栏入口的定位。侧边菜单换成顶栏后，旧测试统一从这里进页面。
import type { Locator, Page } from '@playwright/test';

import { expect } from '@playwright/test';

/** 顶栏入口的固定代号，和页面上的名称、语言无关。 */
export type Entry = 'org' | 'role' | 'today' | 'user';

/** 一个入口。没有权限时页面上没有它。 */
export const entry = (page: Page, key: Entry) => page.getByTestId(`nav-${key}`);

/** 点入口进页面，同一入口下的其他页再点第二行。 */
export async function openEntry(page: Page, key: Entry, sub?: string) {
  await entry(page, key).click();
  if (!sub) return;
  await page
    .getByTestId('sub-nav')
    .getByRole('link', { exact: true, name: sub })
    .click();
}

/** 外框画出来的一个入口。 */
export interface Drawn {
  name: string; // 显示的名称
  path: string; // 页面地址
}

/** 一块区域里的全部链接。地址只留网址井号后的页面部分。 */
function links(box: Locator): Promise<Drawn[]> {
  return box.getByRole('link').evaluateAll((items) =>
    items.map((item) => ({
      name: item.textContent?.trim() ?? '',
      path: new URL((item as HTMLAnchorElement).href).hash.slice(1),
    })),
  );
}

/** 逐个点开入口，收齐顶栏或底栏、第二行和「更多」里的链接。没有入口的人得到空名单。 */
export async function drawnEntries(page: Page) {
  const nav = page.getByTestId('main-nav');
  const top = await links(nav);
  const found = [...top];
  for (const { path } of top) {
    const link = nav.locator(`a[href$="#${path}"]`);
    await link.click();
    // 当前入口标出来后，第二行才是这个入口下的页面。
    await expect(link).toHaveAttribute('aria-current', 'page');
    found.push(...(await links(page.getByTestId('sub-nav'))));
    if (path !== '/app/more') continue;
    await expect(
      page.getByRole('heading', { level: 1, name: '更多' }),
    ).toBeVisible();
    found.push(...(await links(page.locator('.shell-body main'))));
  }
  return found;
}

/** 浅色和深色收在头像菜单里，已经是要的那种就不动。 */
export async function setTheme(page: Page, theme: 'dark' | 'light') {
  const dark = await page
    .locator('html')
    .evaluate((el) => el.classList.contains('dark'));
  if (dark === (theme === 'dark')) return;
  await page.getByRole('button', { name: /^本人菜单 / }).click();
  await page
    .getByRole('menuitem', { name: theme === 'dark' ? '换成深色' : '换成浅色' })
    .click();
}
