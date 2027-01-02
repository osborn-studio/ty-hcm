// 没有目录权限的人看到一句说明和找谁，没有假入口。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import Welcome from '../index.vue';

vi.mock('@vben/locales', () => ({
  useI18n: ({ messages }: any) => ({
    t: (key: string) => messages['zh-CN'][key],
  }),
}));

it('主标题说明没有权限，页面上没有按钮和链接', () => {
  const view = mount(Welcome);
  // 浏览器测试靠这个编号找说明。
  expect(view.find('[data-testid=no-access]').exists()).toBe(true);
  expect(view.get('h1').text()).toBe(
    '当前账号尚未获得目录访问权限，请联系管理员。',
  );
  expect(view.find('a, button').exists()).toBe(false);
});
