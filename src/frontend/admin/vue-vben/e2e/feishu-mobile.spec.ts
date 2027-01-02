// 手机上只在飞书客户端里用。两部手机从飞书工作台打开应用，把常用的几件事从头走到尾。
// 真实后端、真实页面、真实 PostgreSQL，飞书是本机模拟的，用 e2e/feishu-live/run.sh 准备和运行。
// 每一屏都查：没有横向滚动，能点的不小于 44px，输入框不小于 16px。
// 相机、键盘、侧滑手势和真实的标题栏本机没有，要在真机上再看一遍。
import type { Locator, Page } from '@playwright/test';

import type { Kind } from './feishu-live/phone';

import { Buffer } from 'node:buffer';

import { expect } from '@playwright/test';

import { secret } from './feishu-live/backend';
import { button, entered, entry, me, submit } from './feishu-live/live';
import {
  away,
  eachPhone,
  goBack,
  openApp,
  phones,
  reachable,
  snapshot,
  step,
  titled,
} from './feishu-live/phone';
import { input } from './personnel/applicant';

// 虚构账号，口令相同，准备环境时随机生成。
const employee = 'sample_employee'; // 一店普通员工，没有人事权限
const store = 'sample_store'; // 一店店长，只能查看
const officer = 'unified_member'; // 经办 HR，能确认到岗
const boss = 'independent_checker'; // 审批人

const entryPage = /#\/app\/my-entry/;
const profilePage = /#\/app\/my-profile/;
const todayPage = /#\/app\/today/;

/** 手机底栏。 */
const tabs = (page: Page) => page.getByRole('navigation').first();

/** 底栏一直在，里面是这几项，不挡住最后一行内容。 */
async function tabbar(page: Page, names: string[]) {
  const links = tabs(page).getByRole('link');
  await expect(links).toHaveText(names);
  for (const link of await links.all()) await reachable(link);
}

eachPhone(
  '首次绑定：绑一次直接到我的资料，再打开不用再绑',
  async (live, kind) => {
    const person = live.member('示例甲');
    const device = await live.open({
      client: true,
      person,
      phone: phones[kind],
      size: 'mobile',
    });
    const page = await device.page();
    await page.goto(entry);
    await expect(page.getByText('当前飞书身份：示例甲')).toBeVisible();
    // 标题栏已经写着应用名，页面里不再放标志。
    await expect(page.locator('img[src*="hcm.svg"]')).toHaveCount(0);
    await step(page, kind, '01-首次绑定');
    await submit(page, employee);
    await entered(page);
    await expect(page).toHaveURL(profilePage);
    await titled(page, '我的资料');
    await tabbar(page, ['我的']);
    await step(page, kind, '02-我的资料');
    // 关掉窗口再从工作台打开，直接进来。
    const again = await device.page();
    await again.goto(entry);
    await entered(again);
    await expect(again).toHaveURL(profilePage);
    expect(await me(device)).toBe(employee);
  },
);

/** 「我的入职」里一份材料的卡片、拍照框和选文件框。 */
function material(page: Page, slot: string) {
  const row = page.locator(`[data-entry="${slot}"]`);
  const files = row.locator('input[type=file]');
  return {
    album: files.and(row.locator(':not([capture])')),
    camera: files.and(row.locator('[capture]')),
    row,
  };
}

/** 拍照直接开后置相机，选文件的框不带相机要求，飞书才会给相册。 */
async function bothWays(row: Locator, camera: Locator, album: Locator) {
  await reachable(row.getByRole('button', { name: '拍照' }));
  await expect(row.getByRole('button', { name: '选照片或文件' })).toBeVisible();
  await expect(camera).toHaveAttribute('accept', 'image/*');
  await expect(camera).toHaveAttribute('capture', 'environment');
  await expect(album).toHaveAttribute('accept', /^image\/jpeg.*\.pdf$/);
}

eachPhone(
  '我的入职：拍照和从相册选都能交，断网后接着传',
  async (live, kind) => {
    const { page } = await openApp(live, kind, secret('applicant'));
    await expect(page).toHaveURL(entryPage);
    await titled(page, '我的入职');
    await tabbar(page, ['我的']);
    await step(page, kind, '03-我的入职');
    await docked(page);
    const card = material(page, 'BANK_CARD');
    await card.row.scrollIntoViewIfNeeded();
    await bothWays(card.row, card.camera, card.album);
    // 苹果手机的原图本机打不开，要说清怎么办。
    await card.album.setInputFiles({
      buffer: Buffer.from('not a real photo'),
      mimeType: 'image/heic',
      name: 'IMG_0001.HEIC',
    });
    await expect(card.row.getByRole('alert')).toContainText('HEIC');
    await step(page, kind, '04-苹果原图打不开');
    // 拍完就传，中途断网，文件还在。
    await page.route('**/my-entry/photo', (route) => route.abort('failed'));
    await card.camera.setInputFiles(await snapshot(page, 'BANK_CARD', 'a.png'));
    await expect(card.row.getByRole('alert')).toContainText('文件还在');
    await step(page, kind, '05-拍照后断网');
    await page.unroute('**/my-entry/photo');
    await card.row.getByRole('button', { name: '重新上传' }).click();
    await expect(page.getByText('银行卡照片已交，已保存')).toBeVisible();
    await step(page, kind, '06-照片已交');
  },
);

/** 底部按钮紧贴底栏，中间不留空。 */
async function docked(page: Page) {
  const [bar, menu] = await Promise.all([
    page.locator('.entry-bar').boundingBox(),
    tabs(page).boundingBox(),
  ]);
  if (!bar || !menu) throw new Error('没有找到底部按钮或底栏');
  expect(Math.abs(menu.y - bar.y - bar.height)).toBeLessThan(2);
}

/** 点进去时弹出哪种键盘。 */
async function keyboard(page: Page, key: string, mode: string) {
  const field = page.locator(`[id="entry-${key}"]`);
  await expect(field).toHaveAttribute('inputmode', mode);
}

eachPhone('我的入职：填一半切走会自动保存，返回先提醒', async (live, kind) => {
  const { page } = await openApp(live, kind, secret('applicant'));
  await page.getByRole('button', { name: /^去\s*填\s*写$/ }).click();
  await expect(page.locator('[id="entry-phone"]')).toBeVisible();
  // 号码用数字键盘，证件号最后一位可以是 X。
  await keyboard(page, 'phone', 'tel');
  await keyboard(page, 'bank.number', 'numeric');
  await input(page, 'name', '合成填报员');
  await input(page, 'phone', '13900000079');
  await reachable(button(page, '下一步：上传照片和材料'));
  await step(page, kind, '07-填写资料');
  await docked(page);
  // 没保存就按返回，先问一句，再按一次只收起这句话。
  await goBack(page);
  const ask = page.getByRole('dialog', { name: '有内容还没保存' });
  await expect(ask).toBeVisible();
  await step(page, kind, '08-返回前提醒');
  await goBack(page);
  await expect(ask).toBeHidden();
  await expect(page.locator('[id="entry-name"]')).toHaveValue('合成填报员');
  // 切到别的应用时存一次，回来说明结果。
  const saved = page.waitForResponse((r) => r.url().endsWith('/my-entry/save'));
  await away(page, true);
  const reply = await saved;
  expect(reply.status()).toBe(200);
  await away(page, false);
  await expect(page.getByText('离开时已自动保存')).toBeVisible();
  await step(page, kind, '09-切回来已保存');
  // 关掉窗口重开，填过的还在。
  await page.reload();
  await entered(page);
  await page
    .getByRole('button', { name: /^(?:去\s*填\s*写|修\s*改)$/ })
    .click();
  await expect(page.locator('[id="entry-name"]')).toHaveValue('合成填报员');
  // 内容都存过，返回就回到首页，不退出应用。
  await goBack(page);
  await expect(page.locator('[id="entry-name"]')).toHaveCount(0);
  await expect(page).toHaveURL(entryPage);
});

/** 审批人从今日点开待批的入职单，证件照片看完才能点同意。 */
async function review(page: Page) {
  await expect(page).toHaveURL(todayPage);
  await button(page, '看并处理').first().click();
  const drawer = page.getByRole('dialog', { name: '处理单据' });
  await expect(drawer.getByText('合成待批员').first()).toBeVisible();
  const agree = drawer.getByRole('button', { name: /^同\s?意$/ });
  await expect(agree).toBeEnabled({ timeout: 20_000 });
  return { agree, drawer };
}

/** 点底栏回到今日，和本人手上的做法一样。 */
async function toToday(page: Page) {
  await tabs(page).getByRole('link', { name: '今日' }).click();
  await expect(page).toHaveURL(todayPage);
}

/** 办完以后今日里没有这张单了。 */
async function gone(page: Page) {
  await toToday(page);
  await expect(page.getByText('现在没有事等你')).toBeVisible();
  await expect(page.getByText('审批合成待批员的入职')).toHaveCount(0);
}

/** 照片放大后按返回只缩小照片，单据还开着；再按一次才关掉这张单。 */
async function backTwice(page: Page, kind: Kind, drawer: Locator) {
  const enlarge = drawer.getByRole('button', { name: /^放\s?大$/ }).first();
  const picture = drawer.locator('figure canvas').first();
  const width = () => picture.evaluate((item) => item.clientWidth);
  const before = await width();
  await enlarge.click();
  // 手机不能双指放大，点了就要真的大一倍，证件上的字才看得清。
  expect(await width()).toBeGreaterThan(before * 1.8);
  await step(page, kind, '12-照片放大');
  await goBack(page);
  await expect(enlarge).toBeVisible();
  await goBack(page);
  await expect(drawer).toBeHidden();
  // 还在应用里，没有退出去。
  await expect(page).toHaveURL(/#\/app\//);
}

eachPhone('经理：先到今日，看完一张入职单点同意', async (live, kind) => {
  const { page } = await openApp(live, kind, boss);
  await expect(page).toHaveURL(todayPage);
  await titled(page, '今日');
  // 账套一直看得见。
  await expect(page.getByRole('banner')).toContainText('独立测试账套');
  await step(page, kind, '10-经理看今日');
  const { agree, drawer } = await review(page);
  await reachable(agree);
  await step(page, kind, '11-看入职单');
  await backTwice(page, kind, drawer);
  await toToday(page);
  const again = await review(page);
  await again.agree.click();
  const sure = page.locator('.ant-popover:visible .ant-btn-primary');
  await expect(sure).toBeVisible();
  await step(page, kind, '13-同意前确认');
  await sure.click();
  await expect(again.agree).toHaveCount(0);
  await gone(page);
  await step(page, kind, '14-同意以后');
});

eachPhone('经理：退回要写原因，写之前按返回不会丢单', async (live, kind) => {
  const { page } = await openApp(live, kind, boss);
  const { drawer } = await review(page);
  const back = drawer.getByRole('button', { name: /^退\s?回$/ });
  await back.click();
  const reason = page.getByRole('dialog', { name: '退回给经办人' });
  const confirm = reason.getByRole('button', { name: '退回给经办人' });
  // 不写原因不能提交。
  await confirm.click();
  await expect(reason.getByText('请输入退回原因')).toBeVisible();
  await reachable(confirm);
  await step(page, kind, '15-退回要写原因');
  // 返回只收起这一层，单据还开着。
  await goBack(page);
  await expect(reason).toBeHidden();
  await expect(drawer).toBeVisible();
  await back.click();
  await reason.locator('textarea').fill('请按已核准的工资标准调整金额');
  await confirm.click();
  await expect(reason).toBeHidden();
  await gone(page);
});

/** 切到别的应用，证件照片马上清空，回来要重新点开。 */
async function cleared(page: Page, dialog: Locator) {
  const picture = dialog.locator('figure canvas').first();
  await expect(picture).toBeVisible();
  await away(page, true);
  await expect(picture).toBeHidden();
  await away(page, false);
  await expect(picture).toBeHidden();
  await dialog
    .getByRole('button', { name: /^查\s?看$/ })
    .first()
    .click();
  await expect(picture).toBeVisible();
}

eachPhone('经办人：核对证件照片，确认到岗', async (live, kind) => {
  const { page } = await openApp(live, kind, officer);
  await expect(page).toHaveURL(todayPage);
  await button(page, '去确认到岗').first().click();
  const dialog = page.getByRole('dialog', { name: /查验本人/ });
  await expect(dialog.getByText('实际到岗日期')).toBeVisible();
  await expect(dialog.locator('figure canvas').first()).toBeVisible();
  await step(page, kind, '16-核对证件');
  await cleared(page, dialog);
  // 写明门店记录出处，勾选核对过了，才能点已到岗。
  await dialog.locator('input.ant-input:visible').first().fill('31');
  await dialog.getByRole('checkbox', { name: /本人、证件/ }).check();
  const arrive = dialog.getByRole('button', { name: '已到岗' });
  await expect(arrive).toBeEnabled();
  await reachable(arrive);
  await step(page, kind, '17-可以确认到岗');
  await arrive.click();
  await expect(page.getByRole('heading', { name: '已入职' })).toBeVisible();
  // 办完以后不能再打开证件照片。
  await expect(page.locator('figure')).toHaveCount(0);
  await step(page, kind, '18-已入职');
});

eachPhone('店长：看名册和员工详情，返回回到名册', async (live, kind) => {
  const { page } = await openApp(live, kind, store);
  await tabs(page).getByRole('link', { name: '员工' }).click();
  await expect(page).toHaveURL(/#\/app\/personnel/);
  await titled(page, '员工清单');
  const row = page.getByRole('button', { exact: true, name: '合成在职员' });
  await expect(row).toBeVisible();
  // 只有本店的人。
  await expect(page.getByText('合成二店员')).toHaveCount(0);
  await step(page, kind, '19-看名册');
  // 店长只看得到岗位和姓名，别的都不出现。
  await row.click();
  const drawer = page.getByRole('dialog', { name: '员工详情' });
  await expect(drawer.getByText('合成在职员').first()).toBeVisible();
  for (const word of ['工资', '证件', '银行卡', '照片', '编辑', '导出'])
    await expect(drawer.getByText(word), word).toHaveCount(0);
  await step(page, kind, '20-员工详情');
  await goBack(page);
  await expect(drawer).toBeHidden();
  await expect(row).toBeVisible();
});

eachPhone('更多：本人的几项都在，解绑要先输口令', async (live, kind) => {
  const { page } = await openApp(live, kind, officer);
  await tabs(page).getByRole('link', { name: '更多' }).click();
  await titled(page, '更多');
  await expect(page.getByRole('link', { name: '我的资料' })).toBeVisible();
  await step(page, kind, '21-更多');
  // 不填口令不能解绑，按返回只关掉这个弹窗。
  await button(page, '解除飞书绑定').click();
  const dialog = page.getByRole('dialog', { name: '解除飞书绑定' });
  await expect(dialog.locator('input[type=password]')).toBeVisible();
  await expect(dialog.getByRole('button', { name: '解除绑定' })).toBeDisabled();
  await step(page, kind, '22-解除绑定');
  await goBack(page);
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(/#\/app\/more/);
});
