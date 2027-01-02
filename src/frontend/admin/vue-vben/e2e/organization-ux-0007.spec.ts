// 组织同名定位、日期往返、分支隔离与错误重试。
import { expect, test } from '@playwright/test';

import { enterGroup, loginUX, origin, setupUX } from './organization-ux.tools';

setupUX();
test('同名定位、清除、折叠和观察日往返', async ({ page }) => {
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/org_unit`);
  const detail = page.getByTestId('org-detail');
  const path = page.getByTestId('org-path');
  await page.getByTestId('org-node-6').click();
  await expect(path).toContainText('滨江店 / 前厅部');
  await page.getByTestId('org-node-7').click();
  await expect(path).toContainText('西湖店 / 前厅部');
  await page.getByTestId('keyword').fill('BJ-QT');
  await page.getByTestId('search').click();
  await expect(path).toContainText('滨江店 / 前厅部');
  await page.getByTestId('clear-org').click();
  await expect(page.getByTestId('org-node-7')).toBeVisible();
  await expect(path).toContainText('滨江店 / 前厅部');
  await page.getByTestId('org-expand').click();
  await expect(page.getByTestId('org-node-6')).toBeHidden();
  await page.getByTestId('org-expand').click();
  await page.getByTestId('org-node-4').click();
  await expect(detail).toContainText('未配置');
  const day = page.getByTestId('org-day');
  await day.fill('2026-12-19');
  await day.press('Tab');
  await expect(page.getByTestId('org-today')).toBeVisible();
  await expect(path).toContainText('滨江店');
  await expect(page.getByTestId('org-review')).toHaveCount(0);
  await page.getByTestId('org-today').click();
  await expect(page.getByTestId('org-review')).toBeVisible();
  await expect(path).toContainText('滨江店');
});
test('分支只读不暴露上级、负责人和写入口，错误后清空并重试', async ({
  page,
}) => {
  await page.setViewportSize({ height: 970, width: 740 });
  await loginUX(page, 'pine');
  const area = page.getByTestId('org-browser');
  await expect(area).toContainText('仅显示当前获权组织');
  await expect(area).not.toContainText(/西湖|天沐|负责人|已核准事项/u);
  await expect(page.getByTestId('org-day')).toHaveCount(0);
  // 手机宽度下组织树收成一个按钮，先点开再选。
  await page.getByTestId('org-node-toggle').click();
  await page.getByTestId('org-node-4').click();
  await expect(page.getByTestId('org-path')).toHaveText('云松品牌 / 滨江店');
  await page.route(
    '**/admin/v1/enterprise-org/visible-tree*',
    (r) => r.abort('timedout'),
    { times: 1 },
  );
  await page.getByTestId('refresh').click();
  await expect(page.getByTestId('load-error')).toBeVisible();
  await expect(page.getByTestId('org-detail')).toHaveCount(0);
  await page.getByTestId('retry').click();
  await expect(area).toContainText('滨江店');
});
