// 证件号码、银行卡号和工资默认遮住，在本机预览的真实后端上核对。
// 只点「查看」，不办理、不改权限，预览里会多出几条查看记录。
import type { Locator, Page } from '@playwright/test';

import type { Session } from './preview/session';

import { expect, test } from '@playwright/test';

import { covered, masked, reveal } from './personnel/masked';
import { answered, guarded, items, refused, signIn } from './preview/session';

guarded();

const daily = 'enterprise-personnel-daily';
const labels = {
  'bank.number': '银行卡号',
  'identity.number': '证件号码',
  salary: '工资金额',
} as const;
type Item = keyof typeof labels;

// 详情响应里这次要核对的部分。
interface Row {
  fields: Record<string, string>; // 可直接显示的内容
  key: string; // 名册定位
  masked?: Partial<Record<Item, string>>; // 遮住的项目和后四位
  salary?: string; // 完整工资，默认不能有
}

// 从花名册打开一位员工，返回抽屉和详情响应。
async function open(page: Page, name: string) {
  const reply = page.waitForResponse(
    (r) =>
      r.url().endsWith(`/${daily}/detail`) &&
      !r.request().postDataJSON().accessOnly,
  );
  await page.getByRole('button', { name }).first().click();
  const response = await reply;
  expect(response.status()).toBe(200);
  const body = (await response.json()) as { items: Row[] };
  const [row] = body.items;
  if (!row) throw new Error('没有读到员工详情');
  const query = response.request().postDataJSON() as object;
  return { drawer: page.getByRole('dialog').last(), query, row };
}

// 有权的每一项都是遮住的样子。
async function hidden(drawer: Locator, row: Row) {
  for (const item of Object.keys(row.masked ?? {}) as Item[])
    await covered(drawer, labels[item]);
}

// 在名册按姓名查一位员工的定位，供没有权限的人直接试探。
async function target(session: Session, search: string) {
  const query = { page: 1, search, size: 20, tab: 'ACTIVE' };
  const reply = await session.call(`${daily}/list`, query);
  answered(reply, [200]);
  const [row] = items<Row>(reply);
  const { snapshot } = reply.body as { snapshot?: string };
  if (!row || !snapshot) throw new Error('名册没有这位样本员工');
  return { ...query, key: row.key, snapshot };
}

test('默认遮住 MSK-01 详情没有完整内容，点了才有', async ({ page }) => {
  const hr = await signIn(page, 'unified_member');
  await hr.visit('personnel');
  const { drawer, row } = await open(page, '合成在职员');
  const keys = Object.keys(row.masked ?? {}) as Item[];
  expect(keys).toEqual(expect.arrayContaining(['bank.number', 'salary']));
  // 原来的字段里一项都不能有，工资一个数字都不给。
  for (const item of ['bank.number', 'identity.number'])
    expect(item in row.fields).toBe(false);
  expect(row.salary ?? '').toBe('');
  expect(row.masked?.salary).toBe('');
  await hidden(drawer, row);
  for (const item of keys) {
    const value = await reveal(drawer, labels[item]);
    // 只比较布尔值，失败时不带出号码。
    const tail = row.masked?.[item] ?? '';
    expect(value.length > 4 && value.includes(tail)).toBe(true);
  }
});

test('默认遮住 MSK-02 关页和换人后重新遮住', async ({ page }) => {
  const hr = await signIn(page, 'unified_member');
  await hr.visit('personnel');
  const first = await open(page, '合成在职员');
  await reveal(first.drawer, '工资金额');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const again = await open(page, '合成在职员');
  await hidden(again.drawer, again.row);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const other = await open(page, '合成上级');
  await hidden(other.drawer, other.row);
});

test('默认遮住 MSK-03 权限版本变化后马上遮住', async ({ page }) => {
  const hr = await signIn(page, 'unified_member');
  await hr.visit('personnel');
  const { drawer, row } = await open(page, '合成在职员');
  await reveal(drawer, '工资金额');
  // 只改浏览器收到的权限版本，不动预览里的真实权限。
  await page.route(`**/${daily}/detail`, (route) =>
    route.request().postDataJSON().accessOnly
      ? route.fulfill({ json: { accessVersion: 'changed' } })
      : route.continue(),
  );
  const shown = drawer.getByRole('button', { name: '遮住 工资金额' });
  await expect(shown).toHaveCount(0, { timeout: 8000 });
  await hidden(drawer, row);
});

test('默认遮住 MSK-04 没有工资权限的人看不到也取不到', async ({ page }) => {
  const store = await signIn(page, 'reviewer_store');
  await store.visit('personnel');
  const { drawer, row } = await open(page, '合成在职员');
  expect('salary' in (row.masked ?? {})).toBe(false);
  await expect(masked(drawer, '工资金额')).toHaveCount(0);
  const where = await target(store, '合成在职员');
  const reply = await store.call(`${daily}/reveal`, {
    item: 'salary',
    target: where,
  });
  refused(reply);
  expect(JSON.stringify(reply.body)).not.toContain('value');
});

test('默认遮住 MSK-05 办理详情的工资也遮住', async ({ page }) => {
  const hr = await signIn(page, 'unified_member');
  const list = await hr.call('enterprise-personnel/entries/list', {
    keyword: '合成待批员',
    page: 1,
    pageSize: 20,
  });
  const [entry] = items<{ caseId: string }>(list);
  if (!entry) throw new Error('没有找到样本入职单');
  const query = { caseId: entry.caseId, purpose: 'DETAIL' };
  const path = 'enterprise-personnel-verify/read';
  const closed = await hr.call(path, query);
  answered(closed, [200]);
  // 只标示有工资这一项，没有金额。
  const view = closed.body as {
    arrangement?: { salary?: string };
    masked?: { salary?: string };
  };
  expect(view.masked?.salary).toBe('');
  expect('salary' in (view.arrangement ?? {})).toBe(false);
  const opened = await hr.call(path, { ...query, reveal: 'salary' });
  answered(opened, [200]);
  const { arrangement } = opened.body as typeof view;
  expect(/^\d+(?:\.\d+)?$/.test(arrangement?.salary ?? '')).toBe(true);
});

test.describe('手机宽度', () => {
  test.use({ viewport: { height: 844, width: 390 } });

  test('默认遮住 MSK-06 「查看」不小于 44px，不横向滚动', async ({ page }) => {
    const hr = await signIn(page, 'unified_member');
    await hr.visit('personnel');
    const { drawer, row } = await open(page, '合成在职员');
    await hidden(drawer, row);
    for (const item of Object.keys(row.masked ?? {}) as Item[]) {
      const button = drawer.getByRole('button', {
        name: `查看 ${labels[item]}`,
      });
      // 抽屉从右侧滑入，等位置停下来再量。
      await expect
        .poll(async () => {
          const box = await button.boundingBox();
          return Boolean(box && box.x + box.width <= 390);
        })
        .toBe(true);
      const box = await button.boundingBox();
      expect(box?.height).toBeGreaterThanOrEqual(44);
      expect(box?.width).toBeGreaterThanOrEqual(44);
    }
    const wide = await page.evaluate(() => {
      const { clientWidth, scrollWidth } = document.documentElement;
      return scrollWidth > clientWidth;
    });
    expect(wide).toBe(false);
  });
});
