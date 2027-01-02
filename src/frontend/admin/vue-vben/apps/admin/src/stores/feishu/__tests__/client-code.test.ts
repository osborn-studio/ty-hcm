// 飞书脚本的加载和取登录码。脚本用替身，不请求任何地址。
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { loadSdk, requestCode } from '../client-code';

const address = 'https://sdk.example.test/h5-js-sdk-1.0.0.js'; // 虚构的固定版本
type Script = HTMLScriptElement;
const added: Script[] = []; // 页面加过的脚本标签

// 拦下脚本标签，由用例决定加载成功还是失败。
beforeEach(() => {
  vi.useFakeTimers();
  added.length = 0;
  vi.stubEnv('VITE_FEISHU_SDK_URL', address);
  vi.spyOn(document.head, 'append').mockImplementation((...nodes) => {
    added.push(...(nodes as Script[]));
  });
});
// 用完还原，不影响后面的用例。
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
  Reflect.deleteProperty(window, 'h5sdk');
  Reflect.deleteProperty(window, 'tt');
});

// 模拟脚本就绪，能力由用例给出。
function install(tt: object) {
  Object.assign(window, { h5sdk: { ready: (run: () => void) => run() }, tt });
}

it('脚本只加一次，加载成功后可用', async () => {
  const first = loadSdk();
  const second = loadSdk();
  expect(added).toHaveLength(1);
  expect(added[0]?.src).toBe(address);
  // 不把当前地址告诉脚本所在的网站。
  expect(added[0]?.referrerPolicy).toBe('no-referrer');
  install({});
  added[0]?.dispatchEvent(new Event('load'));
  await Promise.all([first, second]);
  await loadSdk();
  expect(added).toHaveLength(1);
});

// 一次网络抖动不能让本人整天用不了。
it('脚本加载失败后可以重新加载', async () => {
  const failed = expect(loadSdk()).rejects.toMatchObject({
    reason: 'SCRIPT_FAILED',
  });
  added[0]?.dispatchEvent(new Event('error'));
  await failed;
  const again = loadSdk().catch(() => 'stopped');
  expect(added).toHaveLength(2);
  // 结束第二次加载，不影响后面的用例。
  added[1]?.dispatchEvent(new Event('error'));
  await expect(again).resolves.toBe('stopped');
});

// 弱网时不能一直等。
it('脚本一直没有响应时停下', async () => {
  const failed = expect(loadSdk()).rejects.toMatchObject({
    reason: 'SCRIPT_FAILED',
  });
  await vi.advanceTimersByTimeAsync(10_000);
  await failed;
});

it.each(['', 'http://sdk.example.test/a-1.0.0.js', 'https://a.test/latest.js'])(
  '地址 %j 没有配置、不安全或没有固定版本时不加载',
  // 没有合格的地址就一个请求都不发。
  async (value) => {
    vi.stubEnv('VITE_FEISHU_SDK_URL', value);
    await expect(loadSdk()).rejects.toMatchObject({ reason: 'SCRIPT_FAILED' });
    expect(added).toHaveLength(0);
  },
);

// 只确认本人是谁，不要手机号等资料。
it('用新接口取登录码，不申请任何权限', async () => {
  const requestAccess = vi.fn((input) => input.success({ code: 'c-1' }));
  install({ requestAccess });
  await expect(requestCode('app-1')).resolves.toBe('c-1');
  expect(requestAccess.mock.calls[0]?.[0]).toMatchObject({
    appID: 'app-1',
    scopeList: [],
  });
});

it('新接口不存在或返回 103 时改用旧接口', async () => {
  const requestAuthCode = vi.fn((input) => input.success({ code: 'c-2' }));
  install({ requestAuthCode });
  await expect(requestCode('app-1')).resolves.toBe('c-2');
  expect(requestAuthCode.mock.calls[0]?.[0]).toMatchObject({ appId: 'app-1' });
  // 客户端版本不支持时飞书返回 103。
  install({
    requestAccess: (input: { fail: (e: object) => void }) =>
      input.fail({ errno: 103 }),
    requestAuthCode,
  });
  await expect(requestCode('app-1')).resolves.toBe('c-2');
});

// 很旧的飞书版本。
it('两个接口都没有时提示升级飞书', async () => {
  install({});
  await expect(requestCode('app-1')).rejects.toMatchObject({
    reason: 'CLIENT_OLD',
  });
});

it('飞书没有给登录码，或一直没有回应时停下', async () => {
  install({
    requestAccess: (input: { fail: (e: object) => void }) =>
      input.fail({ errno: 1, errString: 'x' }),
  });
  await expect(requestCode('app-1')).rejects.toMatchObject({
    reason: 'CODE_FAILED',
  });
  // 没有任何回应时也不能卡死。
  install({ requestAccess: () => {} });
  const failed = expect(requestCode('app-1')).rejects.toMatchObject({
    reason: 'CODE_FAILED',
  });
  await vi.advanceTimersByTimeAsync(60_000);
  await failed;
});
