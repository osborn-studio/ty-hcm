// 仅在新建的人工环境验收。改号后停启，再用全新浏览器登录回读。
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { homedir } from 'node:os';
import { chromium } from 'playwright';

const root = homedir() + '/.ty-hcm-per-747285';
const origin = 'http://127.0.0.1:5700/#/app/';
const browser = await chromium.launch({ channel: 'chrome' });

// 使用独立会话，只验证回执，任何失败都不输出表单、请求或密码。
async function login(name) {
  const page = await browser.newPage({ locale: 'zh-CN' });
  await page.goto('http://127.0.0.1:5700/#/auth/login');
  await page.locator('input').first().fill(name);
  const field = page.locator('input[type=password]');
  await field.fill((await readFile(root + '/password', 'utf8')).trim());
  const reply = page.waitForResponse((r) =>
    r.url().endsWith('/admin/v1/login'),
  );
  await field.press('Enter');
  assert.equal((await reply).status(), 200);
  await page.waitForURL(/\/app\//);
  console.log('登录通过', name.startsWith('e2e-') ? '本人' : name);
  return page;
}

// 通过页面核实更新和持久化，避免把样本原本就存在误判为恢复成功。
async function profile(page) {
  await page.goto(origin + 'personnel');
  await page.getByRole('button', { name: '合成异动员' }).first().click();
  const phone = '13800007952';
  // 复查时不再次写入。
  if (process.argv[2] === 'write') await changePhone(page, phone);
  // 无参数时检查原始环境，不依赖之前写入的验收记录。
  if (['read', 'write'].includes(process.argv[2])) {
    await page
      .getByText('+86' + phone, { exact: true })
      .first()
      .waitFor();
    console.log('花名册改号回读通过');
  }
}

// 修改后等待回执，刷新并重新进入同一条记录。
async function changePhone(page, phone) {
  await page.getByRole('button', { name: '修改手机号' }).click();
  const modal = page.getByRole('dialog').last();
  await modal.locator('input.ant-input').first().fill(phone);
  await modal.locator('input.ant-input').last().fill('人工环境重启验收');
  await modal.getByRole('button', { name: /保\s*存/ }).click();
  await page.getByText('手机号已修改').first().waitFor();
  // 修改成功后详情会关闭，按正常路径重新查找同一员工。
  await page.reload();
  await page.getByRole('button', { name: '合成异动员' }).first().click();
}

// 在隔离页面逐个验证各角色。
try {
  const hr = await login('unified_member');
  await profile(hr);
  if (process.argv[2] !== 'read') {
    const self = await login(
      (await readFile(root + '/applicant', 'utf8')).trim(),
    );
    await self.getByRole('button', { name: '去填写' }).waitFor();
    for (const name of [
      'independent_checker',
      'reviewer_store',
      'reviewer_arrival',
      'reviewer_plain',
      'reviewer_second',
      'reviewer_receiver',
      'reviewer_resolver',
    ]) {
      const page = await login(name);
      // 审批页的同意按钮要求已经加载证件原件，借此核对持久化后的材料可读。
      if (name === 'independent_checker') {
        await page.goto(origin + 'workbench/pending');
        await page.getByText('合成待批员', { exact: true }).first().waitFor();
        await page
          .getByRole('button', { name: /处\s*理/ })
          .first()
          .click();
        // 只试探按钮的可用性，不实际提交审批。
        await page.getByRole('button', { name: /同\s*意/ }).click({
          timeout: 20000,
          trial: true,
        });
        console.log('审批原件读取通过');
      }
      // 到岗由独立人员处理。
      if (name === 'reviewer_arrival') {
        await page.goto(origin + 'personnel/entry');
        await page.getByText('合成待岗员', { exact: true }).first().waitFor();
        await page.getByRole('button', { name: '确认到岗' }).first().waitFor();
        console.log('到岗确认入口通过');
      }
      await page.close();
    }
  }
} catch (error) {
  console.error(
    '页面验收失败',
    error.name,
    error.stack
      .split('\n')
      .filter((line) => line.includes('smoke.mjs:'))
      .slice(-2),
  );
  process.exitCode = 1;
} finally {
  await browser.close();
}

// 独立验收结束后沿用实际返回码，不等待浏览器库遗留的定时器。
process.exit(process.exitCode ?? 0);
