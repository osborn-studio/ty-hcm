// 证件号码、银行卡号和工资默认遮住。先确认打开时看不到，再点「查看」取完整内容。
import type { Locator, Page } from '@playwright/test';

import { expect } from '@playwright/test';

type Label = '工资金额' | '证件号码' | '银行卡号'; // 页面上的资料名称
type Scope = Locator | Page; // 详情抽屉或整页

// 一项资料的名称和内容在同一组里。
export function masked(scope: Scope, label: Label) {
  return scope
    .locator('dt')
    .filter({ hasText: label })
    .locator('..')
    .locator('dd');
}

// 号码最多露出后四位，工资一个数字都不露。
export async function covered(scope: Scope, label: Label) {
  const cell = masked(scope, label);
  await expect(cell).toHaveCount(1);
  await expect(cell).toContainText('••••');
  // 失败信息只比较布尔值，防止带出号码和金额。
  const text = await cell.innerText();
  const rule = label === '工资金额' ? /\d/ : /\d{5,}/;
  expect(rule.test(text)).toBe(false);
  return cell;
}

// 点这一项的「查看」，返回去掉按钮文字后的完整内容。
export async function reveal(scope: Scope, label: Label) {
  const cell = await covered(scope, label);
  await cell
    .getByRole('button', { exact: true, name: `查看 ${label}` })
    .click();
  const hide = cell.getByRole('button', { exact: true, name: `遮住 ${label}` });
  await expect(hide).toBeVisible();
  const text = await cell.innerText();
  return text.replace(/遮\s*住/, '').replaceAll(/\s/g, '');
}

// 点「查看」后核对工资和单位，传入页面上的写法，例如 6,300.00 元/月。
export async function salaryShown(scope: Scope, amount: string) {
  const text = await reveal(scope, '工资金额');
  expect(text).toBe(amount.replaceAll(/\s/g, ''));
}
