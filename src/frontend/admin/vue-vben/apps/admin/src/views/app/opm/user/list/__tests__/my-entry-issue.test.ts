// 用户编辑页的激活账号：按钮写清做什么，时间写到分，不显示原始时间。
import { ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import myEntry from '#/locales/langs/zh-CN/myEntry.json';

import MyEntryIssue from '../my-entry-issue.vue';

const flow = vi.hoisted(() => ({
  busy: {} as { value: boolean },
  clear: vi.fn(),
  failure: {} as { value: string },
  issue: vi.fn(),
  pending: {} as { value: boolean },
  read: vi.fn(),
  result: {} as { value: unknown },
  ticket: {} as { value: unknown },
}));
// 用真实中文词条，办理过程换成替身。
vi.mock('@vben/locales', () => ({
  $t: (key: string) =>
    (myEntry as Record<string, string>)[key.replace('myEntry.', '')] ?? key,
}));
vi.mock('#/views/_core/authentication/my-entry-activation', () => ({
  activationState: () => 'issued',
  useActivation: () => flow,
}));
vi.mock('ant-design-vue', () => ({
  Modal: {
    props: ['open'],
    template: '<section v-if="open"><slot /></section>',
  },
}));

// 每条都从没有查过开始。
beforeEach(() => {
  flow.busy = ref(false);
  flow.failure = ref('');
  flow.pending = ref(false);
  flow.result = ref();
  flow.ticket = ref();
});

/** 打开窗口，返回显示的文字。 */
async function open() {
  const view = mount(MyEntryIssue, {
    global: {
      stubs: {
        'a-button': { template: '<button><slot /></button>' },
        'a-popconfirm': { template: '<i />' },
      },
    },
    props: { userId: 12 },
  });
  await view.get('button').trigger('click');
  await flushPromises();
  return view.text();
}

it('按钮写「激活账号」', async () => {
  expect(await open()).toContain('激活账号');
});

// 三处时间同一种写法。
it.each([
  ['ticket', { expiresAt: '2027-01-03T02:30:00Z', issueNo: '1' }],
  ['result', { expiresAt: '2027-01-03T02:30:00Z', issueNo: '1' }],
  ['result', { issueNo: '1', usedAt: '2027-01-03T02:30:00Z' }],
] as const)('%s 的时间写成年月日时分 %o', async (kind, row) => {
  flow[kind].value = row;
  const text = await open();
  expect(text).toMatch(/2027-01-0\d \d\d:30/);
  expect(text).not.toContain('T02:30');
});
