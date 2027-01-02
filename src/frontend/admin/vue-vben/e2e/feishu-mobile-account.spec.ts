// 飞书手机里的账号页面：修改密码、用凭据设新密码、管理员当面重置、对应员工和待核对应。
// 与 feishu-mobile 同一套环境和两部手机，同样用 e2e/feishu-live/run.sh 准备和运行。
import type { Page } from '@playwright/test';

import type { Live } from './feishu-live/live';

import { randomUUID } from 'node:crypto';

import { expect } from '@playwright/test';

import { origin } from './feishu-live/backend';
import { button, choose, entry, wrong } from './feishu-live/live';
import {
  eachPhone,
  goBack,
  openApp,
  phones,
  reachable,
  step,
  titled,
} from './feishu-live/phone';

const employee = 'sample_employee'; // 一店普通员工
const admin = 'operator'; // 系统管理员
const boss = 'independent_checker'; // 审批人
const officer = 'unified_member'; // 经办 HR，能看完整号码

/** 随机的合格新密码，收尾时查它没有留下。 */
function fresh(live: Live) {
  const value = `new-${randomUUID()}`;
  live.extra.push({ label: '新密码', value });
  return value;
}

eachPhone('修改密码：写错说清怎么改，返回回到原页', async (live, kind) => {
  const { page } = await openApp(live, kind, employee);
  await choose(page, '修改密码');
  await expect(page).toHaveURL(/#\/app\/password/);
  await titled(page, '修改密码');
  await step(page, kind, '23-修改密码');
  const next = fresh(live);
  await page.getByLabel('旧密码').fill(wrong(live));
  await page.getByLabel('新密码', { exact: true }).fill(next);
  await page.getByLabel('再输入一次新密码').fill(next);
  const send = button(page, '修改密码');
  await send.click();
  await expect(page.getByText('旧密码不对')).toBeVisible();
  // 说明出现后，按钮仍在屏幕里点得到。
  await reachable(send);
  await step(page, kind, '24-旧密码不对');
  await goBack(page);
  await expect(page).toHaveURL(/#\/app\/my-profile/);
});

eachPhone('忘记密码：绑定页能用凭据设，返回只关弹窗', async (live, kind) => {
  const person = live.member('示例甲');
  const phone = phones[kind];
  const device = await live.open({
    client: true,
    person,
    phone,
    size: 'mobile',
  });
  const page = await device.page();
  await page.goto(entry);
  await expect(page.getByText('当前飞书身份：示例甲')).toBeVisible();
  await button(page, '我有重置凭据').click();
  const dialog = page.getByRole('dialog', { name: '用凭据设置新密码' });
  await expect(dialog.getByLabel('重置凭据')).toBeVisible();
  await reachable(dialog.getByRole('button', { name: '设置新密码' }));
  await step(page, kind, '25-用凭据设新密码');
  await goBack(page);
  await expect(dialog).toBeHidden();
  await expect(page.getByText('当前飞书身份：示例甲')).toBeVisible();
});

/** 在用户页按姓名找到一个人，打开编辑。 */
async function edit(page: Page, name: string) {
  await page.goto(`${origin}/#/app/opm/user/list`);
  const search = page.getByPlaceholder('搜索姓名或登录名');
  await search.fill(name);
  await search.press('Enter');
  // 等到只剩要找的人。
  const rows = page.locator('[data-testid="edit"]:visible');
  await expect(rows).toHaveCount(1);
  await rows.click();
}

eachPhone('管理员：当面重置密码，凭据看得全', async (live, kind) => {
  const { page } = await openApp(live, kind, admin);
  await edit(page, '合成在职员');
  const open = button(page, '重置密码');
  await expect(open).toBeVisible();
  // 这一步会等「登录成功」的提示条收起，免得它盖住按钮。
  await step(page, kind, '26-编辑用户');
  await reachable(open);
  await open.click();
  const dialog = page.getByRole('dialog', { name: '重置密码' });
  const send = dialog.getByRole('button', { name: '已当面核对，发凭据' });
  await reachable(send);
  await step(page, kind, '27-发凭据前');
  await send.click();
  await expect(dialog).toContainText('凭据只显示这一次');
  const text = (await dialog.textContent()) ?? '';
  const shown = text.match(/(?:[A-Z2-7]{4}-){6}[A-Z2-7]{2}/)?.[0] ?? '';
  expect(shown).not.toBe('');
  // 两种写法都不能留在日志和数据库里。
  for (const value of [shown, shown.replaceAll('-', '')])
    live.extra.push({ label: '重置凭据', value });
  await reachable(dialog.getByText(shown));
  await step(page, kind, '28-一次性凭据');
  // 返回只关这个弹窗，用户编辑还开着。
  await goBack(page);
  await expect(dialog).toBeHidden();
  await expect(open).toBeVisible();
});

/** 离开前先问，按返回只收起这句话，填的内容还在；放弃以后才关掉。 */
async function keepDraft(page: Page) {
  const reason = page.getByTestId('link-reason');
  await reason.fill('新员工入职，开通账号');
  await goBack(page);
  const ask = page.getByRole('alertdialog');
  await expect(ask).toBeVisible();
  await goBack(page);
  await expect(ask).toBeHidden();
  await expect(reason).toHaveValue('新员工入职，开通账号');
}

eachPhone('管理员：找人对应账号，返回先问', async (live, kind) => {
  const { page } = await openApp(live, kind, admin);
  await edit(page, '合成在职员');
  const open = page.getByTestId('link-open');
  await open.scrollIntoViewIfNeeded();
  await open.click();
  await expect(page.getByTestId('link-query')).toBeVisible();
  // 这位管理员没有花名册范围，说明旁边带着换个来源的按钮。
  const other = page.getByTestId('link-use-list');
  await expect(page.getByTestId('link-people-issue')).toBeVisible();
  await reachable(other);
  await step(page, kind, '29-换人时找员工');
  await reachable(page.getByTestId('link-next'));
  await keepDraft(page);
  // 没填全就点下一步，说明出现在按钮上方，两个都看得到。
  await page.getByTestId('link-next').click();
  await expect(page.getByTestId('link-problem')).toBeVisible();
  await reachable(page.getByTestId('link-next'));
  await step(page, kind, '30-没选人不能提交');
  await goBack(page);
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: '放弃更改' })
    .click();
  await expect(page.getByTestId('link-query')).toHaveCount(0);
});

eachPhone('经办人：点开完整号码，号码和按钮不挤', async (live, kind) => {
  const { page } = await openApp(live, kind, officer);
  await page.goto(`${origin}/#/app/personnel`);
  await page.getByRole('button', { exact: true, name: '合成在职员' }).click();
  const drawer = page.getByRole('dialog', { name: '员工详情' });
  // 平时只显示后几位，点了才取完整的。
  const reveal = drawer.getByRole('button', { name: /^查看/ }).first();
  await expect(reveal).toBeVisible();
  await reveal.scrollIntoViewIfNeeded();
  await reachable(reveal);
  await step(page, kind, '31-号码只显示后几位');
  await reveal.click();
  await expect(
    drawer.getByRole('button', { name: /^遮住/ }).first(),
  ).toBeVisible();
  await step(page, kind, '32-点开完整号码');
  await goBack(page);
  await expect(drawer).toBeHidden();
});

/** 点底栏的「更多」。手机上只有底栏这一个导航。 */
async function more(page: Page) {
  const tabs = page.getByRole('navigation').first();
  await tabs.getByRole('link', { name: '更多' }).click();
}

eachPhone('AI 工具：从更多进，返回回到更多', async (live, kind) => {
  await live.backend.restart({ PLAT_AGENT_ACCESS: '1' });
  const { page } = await openApp(live, kind, officer);
  await more(page);
  await button(page, 'AI 工具').click();
  await expect(page).toHaveURL(/#\/app\/ai-tools/);
  await titled(page, 'AI 工具');
  await step(page, kind, '33-AI工具');
  await goBack(page);
  await expect(page).toHaveURL(/#\/app\/more/);
});

eachPhone('经理：从更多看我的授权范围', async (live, kind) => {
  const { page } = await openApp(live, kind, boss);
  await more(page);
  await page.getByRole('link', { name: '我的授权范围' }).click();
  await titled(page, '我的授权范围');
  await expect(page.getByText(/当前范围数|当前有效范围/).first()).toBeVisible();
  await step(page, kind, '34-我的授权范围');
  await goBack(page);
  await expect(page).toHaveURL(/#\/app\/more/);
});

eachPhone('管理员：不能重置时写明原因', async (live, kind) => {
  const { page } = await openApp(live, kind, admin);
  await edit(page, admin);
  // 自己的密码到「修改密码」里改，这里没有按钮。
  await expect(page.getByText('不能给自己重置')).toBeVisible();
  await expect(button(page, '重置密码')).toHaveCount(0);
  await step(page, kind, '35-不能给自己重置');
});
