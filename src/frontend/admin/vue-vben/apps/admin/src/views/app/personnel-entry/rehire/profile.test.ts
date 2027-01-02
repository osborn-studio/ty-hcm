// 再入职先看原来的工作，再看这次要办什么。旧资料只读，不当默认值。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import Profile from './profile.vue';

vi.mock('@vben/locales', () => import('../intake/__tests__/zh'));

// 虚构旧档：证件过期要重交，银行卡还能用。
const former = {
  employmentNo: '000009',
  history: {
    company: '合成公司',
    position: '合成店员',
    staffNo: '000009',
    lastDay: '2026-12-01',
  },
  profile: { name: '合成返聘员', identityType: 'CN_ID', bankName: '合成银行' },
  reenter: ['identity'],
};

// 直接挂载，不经过发起面板。
function mount(value: object) {
  const host = document.createElement('div');
  const app = createApp(Profile, { former: value });
  app.mount(host);
  // 标题单独取出来，正文里也有「原来的档案」这几个字。
  const titles = [...host.querySelectorAll('h2')].map((h) => h.textContent);
  return { app, host, text: host.textContent ?? '', titles };
}

// 原公司、岗位、工号、最后工作日排在最前。
it('先给原来的工作要点，再给旧档案和这次要办的事', () => {
  const { app, host, text, titles } = mount(former);
  expect(titles).toEqual(['上次在职情况', '原来的档案']);
  expect(text.indexOf('这次要办的')).toBeGreaterThan(text.indexOf('合成银行'));
  const first = host.querySelector('dl')?.textContent ?? '';
  for (const part of ['合成公司', '合成店员', '000009', '2026-12-01'])
    expect(first).toContain(part);
  expect(text).toContain('本次入职日期要晚于 2026-12-01。');
  app.unmount();
});

// 证件类型写名称，要重新交的说清楚。
it('证件类型不显示内部代码，失效资料写明要重新交', () => {
  const { app, text } = mount(former);
  expect(text).toContain('居民身份证');
  expect(text).not.toContain('CN_ID');
  expect(text).toContain('证件资料已失效或未留存，请本人重新填写并拍照。');
  app.unmount();
});

// 没有权限看旧资料时整块不出现，不留空标题。
it('没有可看的旧资料时不留空标题', () => {
  const { app, titles } = mount({ history: {}, profile: {}, reenter: [] });
  expect(titles).toEqual([]);
  app.unmount();
});
