// 01-02c 真撤甲仅余乙：独立管理人通过原直授页面撤销，候选裁剪不参与证明。
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { headline, rowAction } from './directory-row.tools';
import { filter, row } from './holo-directory.tools';
import { openOrg01, openOrg01Menu } from './org01-ui.tools';

test.use({ channel: 'chrome', locale: 'zh-CN', trace: 'off' });
test.setTimeout(180_000);

test('真实撤甲后确认前双零，确认乙仅一次并回读菜单', async ({ browser }) => {
  const memberContext = await browser.newContext();
  const operatorContext = await browser.newContext();
  const member = await memberContext.newPage();
  const operator = await operatorContext.newPage();
  try {
    await openOrg01(member, 'HR01_RESELECT_MEMBER');
    await openOrg01(operator, 'HR01_OPERATOR');
    await openOrg01Menu(operator, 'user');
    const username = process.env.HR01_RESELECT_MEMBER_USER;
    if (!username) throw new Error('缺少待重选成员样本');
    // 等查询结果换上来再点，免得点到查询前清单里别人的那一行。
    const found = await filter(operator, 'users', username);
    expect(found.items).toHaveLength(1);
    await expect(headline(operator)).toHaveText(/找到 1 个账号/);
    await rowAction(row(operator, username), 'access-detail');
    const item = process.env.HR01_REVOKE_ITEM;
    if (!item) throw new Error('缺少真实撤权事项样本');
    const record = operator
      .getByTestId('direct-record')
      .filter({ hasText: item });
    await record.getByTestId('direct-revoke').click();
    await operator.getByTestId('direct-reason').fill('01-02c 隔离真实撤权');
    await operator.getByTestId('direct-preview').click();
    await operator.getByTestId('direct-confirm').click();
    await expect(operator.getByTestId('direct-impact')).toHaveCount(0);
    const selections: string[] = [];
    const business: string[] = [];
    member.on('request', (request) => {
      const path = new URL(request.url()).pathname;
      if (path.endsWith('/books/select')) selections.push(path);
      if (/\/admin\/v1\/(?:hcm|enterprise-)/u.test(path)) business.push(path);
    });
    await member.reload();
    await expect(member.getByTestId('book-pending')).toBeVisible();
    expect(selections).toEqual([]);
    expect(business).toEqual([]);
    const book = process.env.HR01_NEXT_BOOK_ID;
    if (!book) throw new Error('缺少仅余账套样本');
    await member.getByTestId(`book-${book}`).click();
    await expect(member.getByTestId('workbench-book')).toBeVisible();
    expect(selections).toHaveLength(1);
  } finally {
    await memberContext.close();
    await operatorContext.close();
  }
});
