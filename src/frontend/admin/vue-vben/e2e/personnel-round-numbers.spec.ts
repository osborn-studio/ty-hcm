// 号段与锁期。全程顺序操作，每个顺序必须从独立库启动。
import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { button, login, openPage } from './personnel/browser';
import { approve, pending } from './personnel/lifecycle';
import { entry, fresh, inspect, round, sign, signal } from './personnel/retest';

const mode = round();
const people = ['合成候号甲', '合成候号乙'];
if (mode?.endsWith('-b')) people.reverse();

// 真实办理调薪并批准的前一步失败时，由命令中止，不对其他单加锁。
test('R2 P118 生效日前锁定', async () => {
  test.skip(mode !== 'freeze');
  await signal('freeze');
});

// 两人同一编制条件，必须见到工号错误原文，其他冲突不得当作号尽。
async function send(page: Page, person: string, available: boolean) {
  const row = await entry(page, person);
  await row.getByRole('button', { name: /^核\s*验$/ }).click();
  await button(page, '核验通过，提交审批').click();
  const confirm = button(page, '确定提交');
  const full = page.getByText(/新工号暂无余量/).first();
  await expect(confirm.or(full).first()).toBeVisible();
  if (await confirm.isVisible()) await confirm.click();
  if (available) await expect(button(page, '撤回审批')).toBeVisible();
  else {
    await expect(full).toBeVisible();
    await expect(button(page, '撤回审批')).toHaveCount(0);
  }
}

// 普通单仅在确认到岗后进入名册。
async function roster(page: Page, expected?: string) {
  await login(page);
  await openPage(page, 'personnel');
  await expect(button(page, '合成上级')).toBeVisible();
  const rows = page
    .locator('tr.vxe-body--row')
    .filter({ hasText: /合成候号[甲乙]/ });
  await expect(rows).toHaveCount(expected ? 1 : 0);
  if (expected) {
    await expect(rows).toContainText(expected);
    await expect(rows).toContainText('ST99999');
  }
}

// 甲乙互换受理次序，先受理者才能真正使用末号。
test('R2 P119 先受理者到岗发末号', async ({ page }) => {
  test.skip(!mode?.startsWith('number-'));
  const [first, other] = people;
  await send(page, first, true);
  await fresh(page, (p) => send(p, other, false));
  await fresh(page, async (p) => {
    await pending(p, first);
    await approve(p, first, '119-批准');
  });
  await fresh(page, (p) => roster(p));
  await fresh(page, async (p) => {
    await inspect(p, first);
    await sign(p);
    await button(p, '已到岗').click();
    await expect(p.getByRole('heading', { name: '已入职' })).toBeVisible();
  });
  await fresh(page, (p) => roster(p, first));
});

// 两人分别执行，无法确认留号时回读原单，只能核对办理结果，不能重复到岗。
for (const person of people) {
  test(`R2 P120 存量等待核号 ${person}`, async ({ page }) => {
    test.skip(!mode?.startsWith('waiting-'));
    await inspect(page, person);
    await sign(page);
    await button(page, '已到岗').click();
    await expect(page.getByText(/核对结果|查询结果/).first()).toBeVisible();
    await fresh(page, async (p) => {
      const row = await entry(p, person);
      await expect(row).toContainText(/核对结果|查询结果|核查结果/);
      await expect(row.getByRole('button', { name: '确认到岗' })).toHaveCount(
        0,
      );
    });
    await fresh(page, (p) => roster(p));
  });
}
