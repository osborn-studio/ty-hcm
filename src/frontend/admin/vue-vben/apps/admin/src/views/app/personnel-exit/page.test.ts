// 图45、46的列表与办理页面切换，网络只使用合成的原稿。
import { createApp, nextTick, reactive } from 'vue';

import { expect, it, vi } from 'vitest';

import ExitPage from './index.vue';

const port = vi.hoisted(() => ({
  read: vi.fn(),
  clear: vi.fn(),
  replace: vi.fn(),
}));
const route = reactive<{ name: string; query: Record<string, string> }>({
  name: 'PersonnelExit',
  query: {},
});
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ replace: port.replace }),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('#/api', () => ({
  usePersonnel: (clear: () => void) => {
    port.clear(clear);
    return { approval: { ReadPersonnelPageCompare: port.read } };
  },
  personnelMessage: () => '读取失败',
}));
// 替换子视图，保留入口动作分派和授权回读。
vi.mock('./exit-list.vue', () => ({
  default: {
    data: () => ({
      row: {
        caseId: '1',
        revisionId: '02',
        revisionNo: '3',
        version: '4',
        actions: ['EDIT'],
      },
    }),
    template: "<button @click=\"$emit('open','EDIT',row)\">列表</button>",
  },
}));
vi.mock('./editor.vue', () => ({
  default: {
    props: ['initial', 'original'],
    template: '<p>办理{{initial}}{{original?.explanation}}</p>',
  },
}));
vi.mock('./action-dialog.vue', () => ({ default: { template: '<div />' } }));
vi.mock('./exit-detail.vue', () => ({ default: { template: '<div />' } }));

// 入口只交给办理页随机键，清场后移除。
it('花名册带入一次性原行，失权后关闭办理', async () => {
  route.query = { kind: 'exit', key: 'opaque' };
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  await nextTick();
  expect(host.textContent).toContain('办理opaque');
  port.clear.mock.calls.at(-1)?.[0]();
  await nextTick();
  expect(host.textContent).not.toContain('办理');
  app.unmount();
});

// 不通过地址传姓名和工号。
it('继续填写用原修订定位取稿，页面回填获权说明', async () => {
  route.query = {};
  const employee = { employmentNo: '007' };
  port.read.mockResolvedValue({
    employee,
    draft: { exit: { employmentNo: '007', explanation: '合成原因' } },
  });
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  host.querySelector('button')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('办理合成原因'));
  expect(port.read).toHaveBeenCalledWith({
    caseId: '1',
    revisionId: '02',
    revisionNo: '3',
    expectedVersion: '4',
  });
  app.unmount();
});
