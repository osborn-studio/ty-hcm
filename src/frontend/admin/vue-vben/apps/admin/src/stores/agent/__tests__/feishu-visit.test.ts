// 在浏览器里用飞书登录会离开本页，短码要跟着回来。
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { useFeishuFlow } from '#/stores/feishu/login-flow';

import { holdVisit, takeVisit } from '../visit';

// 只走到跳转授权页为止，后面的登录另有测试。
const begin = vi.hoisted(() => vi.fn());
vi.mock('#/api/composables/feishu', () => ({
  feishuLogin: { BeginFeishu: begin },
}));
vi.mock('#/router', () => ({ router: { currentRoute: { value: {} } } }));
vi.mock('#/stores/password', () => ({ encryptPassword: () => 'cipher' }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/stores', () => ({ useAccessStore: () => ({}) }));
vi.mock('../../authentication.store', () => ({ useAuthStore: () => ({}) }));

const { startBrowser } = useFeishuFlow();
const url = 'https://auth.example.test/authorize?state=s-1'; // 虚构的授权页
let saved = ''; // 跳转那一刻本标签页存了什么

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
  saved = '';
  takeVisit();
  vi.spyOn(window.location, 'assign').mockImplementation(() => {
    saved = JSON.stringify({ ...sessionStorage });
  });
});
afterEach(() => vi.restoreAllMocks());

// 离开本页时内存里的短码会丢，所以先暂存。
it('跳到授权页之前把短码暂存在本标签页，不进长期存储', async () => {
  begin.mockResolvedValue({ authorizeUrl: url, state: 's-1' });
  holdVisit('BCDF-GHJL');
  await startBrowser();
  expect(saved).toContain('BCDF-GHJL');
  expect(JSON.stringify({ ...localStorage })).not.toContain('BCDF');
});

// 没有离开本页，内存里的还在，不用暂存。
it('没有跳转时不暂存', async () => {
  const log = vi.spyOn(console, 'warn').mockImplementation(() => {});
  begin.mockRejectedValue({ reason: 'FEISHU_BUSY' });
  holdVisit('BCDF-GHJL');
  await startBrowser();
  expect(sessionStorage.length).toBe(0);
  expect(takeVisit()).toBe('BCDF-GHJL');
  expect(JSON.stringify(log.mock.calls)).not.toContain('BCDF');
});
