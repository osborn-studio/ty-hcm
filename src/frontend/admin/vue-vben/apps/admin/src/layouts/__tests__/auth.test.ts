// 登录页外框。飞书手机的标题栏已经写着应用名，页面里不再放标志和名字。
import { ref } from 'vue';

import { shallowMount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import AuthLayout from '../auth.vue';

const phone = vi.hoisted(() => ({ inside: undefined as any })); // 是不是飞书手机
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/layouts', () => ({
  AuthPageLayout: {
    name: 'AuthPageLayout',
    props: ['appName', 'logo', 'pageTitle', 'pageDescription'],
    template: '<i />',
  },
}));
vi.mock('@vben/preferences', () => ({
  preferences: { app: { name: '示例应用' }, logo: { source: '/hcm.svg' } },
}));
vi.mock('#/stores/feishu/phone', () => ({
  useFeishuPhone: () => phone.inside,
}));

beforeEach(() => {
  phone.inside = ref(false);
});

/** 外框交给框架登录页的标志和名字。 */
function brand() {
  const page = shallowMount(AuthLayout).getComponent({
    name: 'AuthPageLayout',
  });
  return [page.props('appName'), page.props('logo')];
}

it('普通浏览器显示标志和应用名', () => {
  expect(brand()).toEqual(['示例应用', '/hcm.svg']);
});

it('飞书手机里不重复标志和应用名', () => {
  phone.inside.value = true;
  expect(brand()).toEqual(['', '']);
});
