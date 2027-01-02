// 组织、岗位、用户和角色清单共用的定位。每行只露一个主要动作，其余先点「更多」。
import type { Locator, Page } from '@playwright/test';

import { expect } from '@playwright/test';

/** 当前显示的目录页，不含缓存里隐藏的页。 */
function directory(page: Page) {
  return page.locator('[data-testid="directory-page"]:visible');
}

/** 页面名写在标题下面。 */
export function pageName(page: Page) {
  return directory(page).getByTestId('page-name');
}

/** 一级标题写现在有几个，没读到时不带数字。 */
export function headline(page: Page) {
  return directory(page).locator('h1');
}

/** 固定列和主表是两份行，按行号把两边一起取出来。 */
async function whole(line: Locator) {
  const first = line.first();
  await expect(first).toBeVisible();
  const id = await first.getAttribute('rowid');
  return directory(line.page()).locator(`tr[rowid="${id}"]`);
}

/** 展开一行的「更多」，已经展开时不动。 */
export async function openMore(line: Locator) {
  const rows = await whole(line);
  const closed = rows.locator(
    '[data-testid="row-more"][aria-expanded="false"]:visible',
  );
  if ((await closed.count()) > 0) await closed.first().click();
}

/** 点一行里的动作。收在「更多」里的先展开。 */
export async function rowAction(line: Locator, id: string) {
  const rows = await whole(line);
  await expect(rows.getByTestId(id).first()).toBeAttached();
  const shown = rows.locator(`[data-testid="${id}"]:visible`);
  if ((await shown.count()) === 0) await openMore(line);
  await shown.first().click();
}

/** 有这个动作的第一行。 */
export function rowWith(page: Page, id: string) {
  return directory(page)
    .locator('tr[rowid]')
    .filter({ has: page.getByTestId(id) })
    .first();
}
