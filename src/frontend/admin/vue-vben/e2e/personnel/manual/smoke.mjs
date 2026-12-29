#!/usr/bin/env node
// 无参数时逐项检查初始样本入口。仅显式 write/read 时进行改号停启验收。
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { homedir } from 'node:os';
import process from 'node:process';

import { chromium, expect } from '@playwright/test';

const root = `${homedir()}/.ty-hcm-per-747285`;
const origin = 'http://127.0.0.1:5700/#/app/';
const browser = await chromium.launch({ channel: 'chrome' });

// 成功回执逐行写入标准输出，仅传入步骤名或公开的测试角色。
function report(message) {
  process.stdout.write(`${message}\n`);
}

// 从本环境独立文件读取登录信息，去除文件末尾的换行。
async function credential(file) {
  const value = await readFile(`${root}/${file}`, 'utf8');
  return value.trim();
}

// 刷新同一账号页面，避免残留的抽屉或筛选影响下一个入口。
async function open(page, path = 'personnel') {
  await page.goto('about:blank');
  await page.goto(origin + path);
}

// 先验证花名册，再检查修改资料和异动表单，不保存。
async function roster(page) {
  await page.getByText('员工详情', { exact: true }).last().waitFor();
  report('花名册通过');
  await page.getByRole('button', { name: '办理异动' }).click();
  await page.getByText('调薪', { exact: true }).click();
  await page.locator('input[inputmode=decimal]:visible').waitFor();
  report('员工异动通过');
  // 换另一位员工查看手机号表单。
  await open(page);
  await page.getByRole('button', { name: '合成上级' }).first().click();
  await page.getByRole('button', { name: '修改手机号' }).click();
  await page.getByText(/^\*?\s*新手机号$/).waitFor();
  report('修改资料通过');
}

// 分别核对新入职、两种导入模板入口。
async function intake(page) {
  await open(page, 'personnel/entry');
  await page.getByText('合成核验员', { exact: true }).first().waitFor();
  await page.getByRole('button', { name: '发起入职' }).click();
  await page.locator('#entry-name').waitFor();
  report('员工入职通过');
  // 模板可操作即可，避免产生下载文件。
  for (const [path, name] of [
    ['personnel/entry', '批量导入'],
    ['personnel', '录入在职员工'],
  ]) {
    await open(page, path);
    await page.getByRole('button', { name }).click();
    await page.getByRole('button', { name: '下载模板' }).click({ trial: true });
    report(`${name} 通过`);
  }
}

// 选定离职对象后，等待当前用工情况和交接项目可见。
async function departure(page) {
  await open(page, 'personnel/exit');
  await page.getByText('合成待离职员', { exact: true }).first().waitFor();
  await page.getByRole('button', { name: '办理离职' }).click();
  await page
    .locator('.ant-select-selection-search-input:visible')
    .first()
    .fill('合成离职员');
  // 从候选中选择目标员工并核对交接入口。
  await page
    .locator('.ant-select-item-option:visible')
    .filter({ hasText: '合成离职员' })
    .click();
  await page.getByText('现在的情况').waitFor();
  await page.getByRole('button', { name: '添加一项' }).waitFor();
  report('员工离职通过');
}

// 重新入职带出原档姓名，新工资应留空。
async function rehire(page) {
  await open(page);
  await page.getByRole('button', { name: '合成异动员' }).first().waitFor();
  await page.getByText('已离职', { exact: true }).first().click();
  await page.getByRole('button', { name: '合成返聘员' }).waitFor();
  await page.getByRole('button', { name: '重新入职' }).click();
  await page.getByText('原来的档案', { exact: true }).waitFor();
  assert.equal(await page.locator('#entry-name').inputValue(), '合成返聘员');
  assert.equal(await page.locator('#entry-amount').inputValue(), '');
  report('重新入职通过');
}

// 仅打开指定受阻单的处理窗口，不变更审批人。
async function blocked(page) {
  await open(page, 'workbench/pending');
  await page.getByText('卡住的单据').first().click();
  await page.getByText('为什么卡住', { exact: true }).first().waitFor();
  await page.getByPlaceholder('请输入姓名或工号').fill('合成审批员');
  await page.getByRole('button', { name: /搜\s*索/ }).click();
  // 搜索前列表也有这位员工，等筛选结果只剩一张单再点处理。
  const processButton = page.getByRole('button', { name: /^处\s*理$/ });
  await expect(processButton).toHaveCount(1);
  await page.getByText('合成审批员', { exact: true }).first().waitFor();
  await processButton.click();
  await page.getByText('处理卡住的单据', { exact: true }).waitFor();
  await page.getByRole('button', { name: '换审批人' }).waitFor();
  report('卡住的单据通过');
}

// 使用独立会话，只验证回执，任何失败都不输出表单、请求或密码。
async function login(name) {
  const page = await browser.newPage({ locale: 'zh-CN' });
  await page.goto('http://127.0.0.1:5700/#/auth/login');
  await page.locator('input').first().fill(name);
  const field = page.locator('input[type=password]');
  await field.fill(await credential('password'));
  const reply = page.waitForResponse((r) =>
    r.url().endsWith('/admin/v1/login'),
  );
  await field.press('Enter');
  // 仅检查登录回执状态。
  const response = await reply;
  assert.equal(response.status(), 200);
  await page.waitForURL(/\/app\//);
  report(`登录通过 ${name.startsWith('e2e-') ? '本人' : name}`);
  return page;
}

// 通过页面核实更新和持久化，避免把样本原本就存在误判为恢复成功。
async function profile(page) {
  await page.goto(`${origin}personnel`);
  await page.getByRole('button', { name: '合成异动员' }).first().click();
  const phone = '13800007952';
  // 复查时不再次写入。
  if (process.argv[2] === 'write') await changePhone(page, phone);
  // 无参数时检查原始环境，不依赖之前写入的验收记录。
  if (['read', 'write'].includes(process.argv[2])) {
    await page.getByText(`+86${phone}`, { exact: true }).first().waitFor();
    report('花名册改号回读通过');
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
  // 初始样本只读验收，保留单据给人工测试。
  if (!process.argv[2]) {
    await roster(hr);
    await intake(hr);
    await departure(hr);
    await rehire(hr);
  }
  // 切换到独立的本人及审核账号。
  if (process.argv[2] !== 'read') {
    const self = await login(await credential('applicant'));
    await self.getByRole('button', { name: '去填写' }).click();
    await self.locator('#entry-name').waitFor();
    report('本人填报通过');
    // 各账号单独使用浏览器上下文。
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
      // 处置权限独立于审批权限。
      if (name === 'reviewer_resolver') await blocked(page);
      // 审批页的同意按钮要求已经加载证件原件，借此核对持久化后的材料可读。
      if (name === 'independent_checker') {
        await page.goto(`${origin}workbench/pending`);
        await page.getByText('合成待批员', { exact: true }).first().waitFor();
        await page
          .getByRole('button', { name: /处\s*理/ })
          .first()
          .click();
        // 只试探按钮的可用性，不实际提交审批。
        await page.getByRole('button', { name: /同\s*意/ }).click({
          timeout: 20_000,
          trial: true,
        });
        report('审批原件读取通过');
      }
      // 到岗由独立人员处理。
      if (name === 'reviewer_arrival') {
        await page.goto(`${origin}personnel/entry`);
        await page.getByText('合成待岗员', { exact: true }).first().waitFor();
        await page.getByRole('button', { name: '确认到岗' }).first().waitFor();
        report('到岗确认入口通过');
      }
      await page.close();
    }
  }
} catch (error) {
  // 失败时只打印错误类型和脚本位置，防止表单内容进入日志。
  const frames = error.stack
    .split('\n')
    .filter((line) => line.includes('smoke.mjs:'))
    .slice(-2);
  process.stderr.write(`页面验收失败 ${error.name}\n${frames.join('\n')}\n`);
  process.exitCode = 1;
} finally {
  await browser.close();
}

// 独立验收结束后沿用实际返回码，不等待浏览器库遗留的定时器。
process.exit(process.exitCode ?? 0);
