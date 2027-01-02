// 顶栏入口的定位。侧边菜单换成顶栏后，旧测试统一从这里进页面。
import type { Page } from '@playwright/test';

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
