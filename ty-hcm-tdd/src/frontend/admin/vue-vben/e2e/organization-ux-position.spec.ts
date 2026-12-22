// 只允许显式启动的隔离 Go 联验入口。所有 API 都转发到临时服务。
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { control, edit, pick, save } from './holo-directory.tools';
import { enterGroup, origin, setupUX } from './organization-ux.tools';

setupUX();
test('从滨江店核对主兼岗互换，返回仍是原店且无业务增权', async ({ page }) => {
  const api = process.env.UX_WRITE_API;
  if (
    !api ||
    !/^http:\/\/127\.0\.0\.1:\d+$/u.test(api) ||
    Number(new URL(api).port) < 10_000
  )
    throw new Error('需要独立临时服务');
  await page.context().route('**/admin/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const response = await route.fetch({
      maxRedirects: 0,
      url: api + url.pathname + url.search,
    });
    await route.fulfill({ response });
  });
  await enterGroup(page);
  await page.goto(`${origin}/app/opm/user/list`);
  await edit(page, '张三');
  for (const org of ['天沐餐饮集团', '滨江店'])
    await pick(page, 'orgUnitIds', org);
  for (const job of ['人事主管', '值班经理'])
    await pick(page, 'positionIds', job);
  await pick(page, 'primaryPositionId', '人事主管');
  await expect(control(page, 'secondary-positions')).toContainText('值班经理');
  await save(page, 'users', 4);
  await page.goto(`${origin}/app/opm/org_unit`);
  await page.getByTestId('org-node-4').click();
  await page.getByTestId('org-accounts').click();
  await expect(page.getByTestId('org-return')).toContainText('滨江店');
  await edit(page, '张三');
  await expect(control(page, 'field-primaryPositionId')).toContainText(
    '人事主管',
  );
  await pick(page, 'primaryPositionId', '值班经理');
  await save(page, 'users', 4);
  await edit(page, '张三');
  await expect(control(page, 'field-primaryPositionId')).toContainText(
    '值班经理',
  );
  await expect(control(page, 'secondary-positions')).toContainText('人事主管');
  await control(page, 'cancel').click();
  await page.getByTestId('org-return').click();
  await expect(page.getByTestId('org-path')).toContainText('滨江店');
});
