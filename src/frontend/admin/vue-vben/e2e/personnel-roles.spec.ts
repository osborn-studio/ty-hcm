// 图 23 是多个实际页面的角色对照，分别截图，不能拼成一页。
import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  applicant,
  button,
  desktop,
  login,
  openPage,
  shot,
} from './personnel/browser';

desktop();
test.skip(process.env.PER_LIFECYCLE !== '1', '第二组独立环境');

// 员工只能进入自己的入职页。
test('图23 本人填写与员工关系分离', async ({ page }) => {
  await login(page, await applicant());
  await expect(button(page, '去填写')).toBeVisible();
  await expect(page.getByText('员工关系', { exact: true })).toHaveCount(0);
  await shot(page, '23-self');
});

// 原单核验和到岗分别使用相应阶段的样本。
test('图23 经办人可核验和确认到岗', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await expect(button(page, '核验').first()).toBeVisible();
  await expect(button(page, '确认到岗').first()).toBeVisible();
  await shot(page, '23-hr');
});

// 无审批任务时不显示其他人的任何待办和处理按钮。
test('图23 未授予审批的账号没有处理入口', async ({ page }) => {
  await login(page, 'reviewer_plain');
  await page.goto(new URL('#/app/workbench/pending', page.url()).href);
  await expect(page).toHaveURL(/\/app\/books$/);
  await expect(page.getByText('我的待办', { exact: true })).toHaveCount(0);
  await expect(button(page, '处理')).toHaveCount(0);
  await shot(page, '23-empty');
});

// 门店视角只看本店进度。
test('图23 门店负责人查看本店入职进度', async ({ page }) => {
  await login(page, 'reviewer_store');
  await openPage(page, 'personnel/entry');
  await expect(
    page.getByText('合成报到员', { exact: true }).first(),
  ).toBeVisible();
  await expect(page.getByText('银行卡号', { exact: true })).toHaveCount(0);
  await shot(page, '23-store');
});
