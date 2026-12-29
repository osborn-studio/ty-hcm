// 挂载真实详情抽屉，验证无权标题移除及办理参数。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import DetailDrawer from '../../detail-drawer.vue';

// 只替换外围路由、网络和窗口。
const lookup = vi.hoisted(() => vi.fn());
const push = vi.hoisted(() => vi.fn());
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    { template: '<div><slot name="extra"/><slot/><slot name="footer"/></div>' },
    { open: vi.fn(), close: vi.fn() },
  ],
}));
vi.mock('#/api', () => ({
  usePersonnel: () => ({ roster: { DetailDaily: lookup } }),
  personnelFailure: (e: { code: number }) => e.code,
}));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('../../shared', () => ({
  PersonnelTag: { template: '<span/>' },
  PersonnelHistory: { template: '<div/>' },
  PersonnelState: {
    props: ['state', 'message'],
    template:
      '<section><slot v-if="state===\'ready\'"/>{{ message }}</section>',
  },
}));

// 所有敏感资料均省略，服务端只允许本公司办理离职。
function mount() {
  const query = { key: 'selected', snapshot: 's', day: '2026-12-28' };
  const app = createApp(DetailDrawer, { query, today: query.day });
  const controls =
    'a-button a-space a-tag a-dropdown a-menu a-menu-item a-tabs a-tab-pane';
  for (const name of controls.split(' ')) {
    app.component(name, {
      template:
        name === 'a-button' ? '<button><slot/></button>' : '<div><slot/></div>',
    });
  }
  const host = document.createElement('div');
  app.mount(host);
  return { app, host, query };
}

// 断言最终渲染结果，不能依靠样式遮挡无权区域。
it('无权卡证工资和备注连标题都没有，办理只传名册定位', async () => {
  const item = {
    key: 'selected',
    fields: { name: '示例甲', staffNo: '0007' },
    actions: ['exit'],
  };
  lookup.mockResolvedValueOnce({ snapshot: 's', items: [item] });
  const { host, app, query } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('示例甲'));
  expect(lookup).toHaveBeenCalledWith(query);
  expect(host.textContent).not.toContain('personnelDetail.pay');
  expect(host.textContent).not.toContain('personnelDetail.note');
  expect(host.textContent).not.toContain('personnelDetail.move');
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  expect(push).toHaveBeenCalledWith({
    name: 'PersonnelExit',
    query: { kind: 'exit', key: 'selected' },
  });
  app.unmount();
});
