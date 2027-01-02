// 用户编辑页里的飞书绑定：已有账号才显示，换一个账号要重新读取。
import { h } from 'vue';

import { mount } from '@vue/test-utils';
import { Form } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import UserDrawer from '../user-drawer.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
// 只核对有没有显示、传入哪个账号。
vi.mock('../feishu-link.vue', () => ({
  default: { name: 'FeishuLink', props: ['userId'], template: '<i />' },
}));
vi.mock('../my-entry-issue.vue', () => ({ default: { template: '<i />' } }));
vi.mock('../password-reset.vue', () => ({ default: { template: '<i />' } }));
// AI 工具登录另有测试，这里不让它去连接口。
vi.mock('../agent-tokens.vue', () => ({ default: { template: '<i />' } }));

/** 打开一个账号的编辑页。 */
function open(id: number | undefined, books: boolean) {
  const options = { org: [], permission: [], position: [], role: [], user: [] };
  const model = { id, realname: '示例甲', username: 'sample' };
  // 表单项要放在真实表单里才能显示。
  return mount({
    render: () =>
      h(Form, { model }, () =>
        h(UserDrawer, { books, modelValue: model, options }),
      ),
  }).findComponent({ name: 'FeishuLink' });
}

it.each([true, false])('已有账号显示绑定状态，选账模式为 %s', (books) => {
  expect(open(12, books).props('userId')).toBe(12);
});

it('新建账号时没有绑定状态', () => {
  expect(open(undefined, true).exists()).toBe(false);
});
