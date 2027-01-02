// 两个固定地址只在启动时处理一次，处理完地址里不能留下任何凭据。
import { beforeEach, expect, it } from 'vitest';

import { captureLanding, offerEntry, takeLanding } from '../landing';

// 每条从干净的地址开始。
beforeEach(() => {
  takeLanding();
  window.history.replaceState(null, '', '/');
});

it('回调取出参数后马上换掉地址，而且不多留一条历史', () => {
  window.history.replaceState(null, '', '/feishu/callback?code=c-1&state=s-1');
  const count = window.history.length;
  captureLanding();
  expect(window.location.href).not.toMatch(/c-1|s-1|callback/);
  expect(window.location.hash).toBe('#/auth/feishu');
  expect(window.history.length).toBe(count);
  // 参数只能取一次，返回键再进来时已经没有了。
  expect(takeLanding()).toEqual({
    code: 'c-1',
    denied: false,
    kind: 'callback',
    state: 's-1',
  });
  expect(takeLanding()).toBeUndefined();
});

// 拒绝时飞书只带回原因和校验值。
it('本人在授权页点了拒绝', () => {
  window.history.replaceState(
    null,
    '',
    '/feishu/callback?error=access_denied&state=s-2',
  );
  captureLanding();
  // 没有登录码，只记下是拒绝。
  expect(takeLanding()).toMatchObject({ code: '', denied: true });
  expect(window.location.search).toBe('');
});

// 别人可以随意拼这个地址。
it('飞书入口不接受地址里带来的内容', () => {
  window.history.replaceState(null, '', '/feishu/entry/?code=x&redirect=//a.b');
  captureLanding();
  expect(takeLanding()).toEqual({ auto: false, kind: 'entry' });
  expect(window.location.href).not.toContain('redirect');
});

it('其他地址原样保留', () => {
  window.history.replaceState(null, '', '/?code=x#/app/workbench');
  captureLanding();
  expect(takeLanding()).toBeUndefined();
  expect(window.location.hash).toBe('#/app/workbench');
});

// 页面之间只在内存里交接。
it('登录页可以带着要回到的页面转到飞书入口', () => {
  offerEntry({ auto: true, target: '/app/personnel' });
  expect(takeLanding()).toEqual({
    auto: true,
    kind: 'entry',
    target: '/app/personnel',
  });
});
