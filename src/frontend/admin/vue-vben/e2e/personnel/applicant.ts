// 员工本人在独立浏览器上下文完成填写，全部材料仅驻留内存。
import type { Page } from '@playwright/test';

import { Buffer } from 'node:buffer';
import process from 'node:process';

import { expect } from '@playwright/test';

import { button, choose, login, shot } from './browser';

// 与后端正式夹具相同的虚构地区，校验位按测试顺序号产生。
export function documentNumber(sequence: string) {
  const body = `99000020000229${sequence}`;
  const weights = [7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2];
  const sum = weights.reduce(
    (total, weight, i) => total + weight * Number(body[i]),
    0,
  );
  return body + '10X98765432'[sum % 11];
}

// 即使填表失败也不回显资料。
export async function input(page: Page, field: string, value: string) {
  await page
    .locator(`[id="entry-${field}"]`)
    .fill(value)
    .catch(() => {
      throw new Error('本人资料控件不可填写');
    });
}

// 返聘沿用原档工资卡，另一个独立库只改卡号，开户行保持不变。
export function returningCard(change: boolean) {
  return change ? '000009876543' : '000012345678';
}

// 从本人表单核对返聘原件信息，只返回比较结果。
async function originalField(page: Page, key: string, expected: string) {
  const value = await page.locator(`[id="entry-${key}"]`).inputValue();
  expect(value === expected).toBe(true);
}

// 本人填写和经办代录使用同一组虚构资料。
export async function enterProfile(page: Page, name: string) {
  await input(page, 'name', name);
  await input(page, 'phone', '13900000079');
  await choose(page, 'identity.kind', '居民身份证');
  await input(page, 'identity.number', documentNumber('080'));
  await input(page, 'bank.name', '合成银行');
  await input(page, 'bank.number', '000012345757');
}

// 首页进入本人资料。没填完写「去填写」，填完写「修改」，只能核对时写「核对并确认」。
export async function openForm(page: Page) {
  await page
    .getByRole('button', { name: /^(?:去\s*填\s*写|修\s*改|核对并确认)$/ })
    .click();
}

// 本人资料和工资卡。
async function profile(page: Page) {
  await openForm(page);
  await enterProfile(page, '合成新同事');
  await saveProfile(page);
}

// 已带出的证件类型和银行卡不能在核对前覆盖。
export async function returningProfile(page: Page, change: boolean) {
  await openForm(page);
  await originalField(page, 'name', '合成返聘员');
  await expect(
    page.locator('[data-entry="identity.kind"] .ant-select-selection-item'),
  ).toHaveText('居民身份证');
  await originalField(page, 'identity.number', documentNumber('001'));
  await originalField(page, 'bank.name', '合成银行');
  await originalField(page, 'bank.number', returningCard(false));
  await input(page, 'phone', '13900000399');
  if (change) await input(page, 'bank.number', returningCard(true));
  // 只核对字段名，未变的开户行不能随改动一起提交。
  const saved = await saveProfile(page);
  const { mask, values } = saved.request().postDataJSON();
  const expected = change ? ['bank.number', 'phone'] : ['phone'];
  expect([...mask].sort()).toEqual(expected);
  expect(Object.keys(values).sort()).toEqual(expected);
}

// 保存资料后才允许重拍两种材料。
async function saveProfile(page: Page) {
  const saved = page.waitForResponse((r) => r.url().endsWith('/my-entry/save'));
  await button(page, '下一步：上传照片和材料').click();
  const response = await saved;
  expect(response.status()).toBe(200);
  return response;
}

// 用纯色图形模拟两种不同材料，不使用设备文件。
export async function syntheticImage(page: Page, slot: string) {
  return page.evaluate(
    (color) => {
      const canvas = document.createElement('canvas');
      const ctx = canvas.getContext('2d');
      if (!ctx) throw new Error('不能生成测试材料');
      ctx.fillStyle = color;
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      return canvas.toDataURL().split(',')[1] ?? '';
    },
    slot === 'ID_BOTH' ? '#446688' : '#886644',
  );
}

// 以页面回执确认归单成功，不读取或打印原件。填表期间仍可重拍。
export async function material(page: Page, slot: string) {
  const row = await send(page, slot);
  await expect(row.getByText('重新拍')).toBeVisible();
}

// 在职员工只能补缺的照片，交上后只读，不再给重拍入口。
export async function absentMaterial(page: Page, slot: string) {
  const row = await send(page, slot);
  await expect(row.getByText('已交')).toBeVisible();
  await expect(row.getByText('重新拍')).toHaveCount(0);
  await expect(row.locator('input[type=file]')).toHaveCount(0);
}

// 两种情况用同一份虚构图片上传，返回这份材料所在的一行。
async function send(page: Page, slot: string) {
  const data = await syntheticImage(page, slot);
  const row = page.locator(`[data-entry="${slot}"]`);
  await row.locator('input[type=file]').setInputFiles({
    buffer: Buffer.from(data, 'base64'),
    mimeType: 'image/png',
    name: 'test.png',
  });
  await expect(row.getByText('未上传')).toHaveCount(0);
  return row;
}

// 上传完成后逐步确认。
export async function upload(page: Page) {
  await page.getByRole('checkbox', { name: /一份文件/ }).check();
  await shot(page, '05');
  await material(page, 'ID_BOTH');
  await material(page, 'BANK_CARD');
  await button(page, '下一步：确认并提交').click();
  await page.getByRole('checkbox', { name: /我确认以上资料/ }).check();
  await shot(page, '06');
  await button(page, '提交给 HR').click();
  await button(page, '确定提交').click();
  await expect(page.getByText('HR 正在核对你的资料')).toBeVisible();
  await shot(page, '08');
}

// 专号由夹具通过正式发放激活凭据的流程初始化。
export async function fillSelf(page: Page) {
  await login(page, 'browser_joiner');
  await profile(page);
  await upload(page);
}

// 旧版返聘按两单切换。第二轮以已截止的历史工作为前置，旧单不得出现在本人入口。
async function returningOrder(page: Page, company: string) {
  const selector = page.locator('header .ant-select-selector');
  if (['bank', 'rehire', 'trip'].includes(process.env.PER_ROUND ?? '')) {
    await expect(page.locator('li[data-entry="profile"]')).toHaveCount(1);
    await expect(selector).toHaveCount(0);
  } else {
    await selector.click();
    await page
      .locator('.ant-select-item-option:visible')
      .filter({ hasText: '入职单 2' })
      .click();
    await expect(page.locator('header .ant-select-selection-item')).toHaveText(
      '入职单 2',
    );
  }
  await expect(page.getByText(company, { exact: false }).first()).toBeVisible();
}

// 返聘时使用原登录和同一合成证件，更改手机、核对原工资卡并重传材料。
export async function fillReturning(
  page: Page,
  change: boolean,
  company: string,
) {
  await login(page, 'joiner1');
  await page.waitForLoadState('networkidle');
  await returningOrder(page, company);
  await shot(page, '21-account');
  await returningProfile(page, change);
  await upload(page);
}
