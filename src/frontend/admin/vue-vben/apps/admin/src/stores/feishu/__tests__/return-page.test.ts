// 登录后只能回到站内名单里的页面。
import { expect, it } from 'vitest';

import { returnPage } from '../return-page';

it.each([
  ['/app/personnel', '/app/personnel'],
  ['%2Fapp%2Fworkbench%2Fpending%3Fid%3D7', '/app/workbench/pending?id=7'],
  ['/hcm/accounts', '/hcm/accounts'],
])('站内页面 %s 可以回去', (raw, expected) => {
  expect(returnPage(raw)).toBe(expected);
});

// 站外、脚本、登录类页面和各种绕过写法都回首页。
it.each([
  undefined,
  '',
  'https://evil.example.test/app/x',
  '//evil.example.test/app/x',
  '%2F%2Fevil.example.test',
  String.raw`/\evil.example.test`,
  'javascript:alert(1)',
  '/auth/login',
  '/auth/feishu',
  '/feishu/entry',
  // 以下是名单内前缀的变形。
  '/app',
  '/application/x',
  '/app/../auth/login',
  '/app//evil.example.test',
  '/app/x#@evil.example.test',
  '/app/x\n',
  '%E0%A4%A',
  ['/app/x'],
])('%j 不能作为要回到的页面', (raw) => {
  expect(returnPage(raw)).toBeUndefined();
});
