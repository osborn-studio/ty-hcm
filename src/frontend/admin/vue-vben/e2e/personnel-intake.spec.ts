// 0018 · 真实浏览器验证文件拒收后的重新选择。
import { Buffer } from 'node:buffer';

import { expect, test } from '@playwright/test';

import { button, desktop, login, openPage, shot } from './personnel/browser';

desktop();

// 无效工作簿不能按网络中断反复上传同一份坏文件。
test('图20 损坏的工作簿只允许重新选文件', async ({ page }) => {
  await login(page);
  await openPage(page, 'personnel/entry');
  await button(page, '批量导入').click();
  await button(page, '已有模板，上传文件').click();
  await page.locator('input[type=file]').setInputFiles({
    buffer: Buffer.from('无效工作簿'),
    mimeType:
      'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    name: '无效.xlsx',
  });
  await expect(page.getByText(/这个文件不能导入/).first()).toBeVisible();
  await shot(page, '20-invalid');
  await expect(button(page, '继续上传')).toHaveCount(0);
  await expect(button(page, '重新上传')).toBeEnabled();
  await button(page, '重新上传').click();
  await expect(
    page.locator('button').filter({ hasText: '点击或把文件拖到这里' }),
  ).toBeVisible();
  await expect(
    page.getByRole('alert').filter({ hasText: '这个文件不能导入' }),
  ).toHaveCount(0);
});
