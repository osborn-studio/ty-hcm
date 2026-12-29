// 真实办理弹窗挂载，验证保存失败和冲突时的草稿。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import ProfilePanel from '../panel.vue';

const save = vi.hoisted(() => vi.fn()); // 保存回执
const basis = vi.hoisted(() => vi.fn()); // 范围依据
const values = { phone: '10000000002', reason: '本人申请' }; // 合成输入
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => ({
  usePersonnel: () => ({
    roster: { ReadProfileBasis: basis, ChangeProfilePhone: save },
  }),
  personnelFailure: (error: { code: number }) => error.code,
  personnelCommand: (write: (data: object) => Promise<unknown>) => write,
}));
vi.mock('@vben/common-ui', () => ({
  useVbenModal: () => [
    { template: '<main><slot/><slot name="footer"/></main>' },
    { open: vi.fn(), close: vi.fn() },
  ],
}));
// 只替换表单容器，不替换业务动作。
vi.mock('#/adapter/form', () => ({
  useVbenForm: () => [
    { template: '<div>draft</div>' },
    { validate: async () => ({ valid: true }), getValues: async () => values },
  ],
}));
vi.mock('../../shared', () => ({
  PersonnelState: { template: '<section><slot/></section>' },
  PersonnelCompare: { props: ['rows'], template: '<div>{{rows}}</div>' },
  PersonnelUpload: { template: '<div/>' },
  PersonnelTag: { template: '<div/>' },
}));

// 同一个人重读后应看到新内容。
const row = {
  actions: ['changePhone'],
  personId: '007',
  fields: { phone: '10000000001' },
};
const read = vi.fn(async () => ({ ...row, fields: { phone: '10000000003' } }));

// 文本内容用于验证新旧对照和操作入口。
function mount() {
  const host = document.createElement('div');
  const app = createApp(ProfilePanel, { entry: 'phone', row, read });
  app.component('a-button', { template: '<button><slot/></button>' });
  // 补全全局注册，避免组件解析警告。
  for (const name of ['a-tabs', 'a-tab-pane', 'a-tag'])
    app.component(name, { template: '<div><slot/></div>' });
  app.mount(host);
  return { app, host };
}

// 冲突不能自动覆盖，最新值与本次输入同时保留。
it('手机号冲突先回读，与草稿并排，用户确认前不重办', async () => {
  basis
    .mockResolvedValueOnce({ personId: '007', basis: 'v1' })
    .mockResolvedValueOnce({ personId: '007', basis: 'v2' });
  save.mockRejectedValueOnce({ code: 409 });
  const { app, host } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('draft'));
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('10000000003'));
  expect(host.textContent).toContain(values.phone);
  expect(save).toHaveBeenCalledTimes(1);
  expect(read).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 旧快照已不可读时不能继续覆盖。
it('冲突后回读失败只能重读，不能提交旧依据', async () => {
  basis.mockResolvedValueOnce({ personId: '007', basis: 'v1' });
  read.mockRejectedValueOnce({ code: 409 });
  save.mockRejectedValueOnce({ code: 409 });
  const { app, host } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('draft'));
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.changed'),
  );
  expect(host.textContent).not.toContain('personnelProfile.continue');
  expect(host.textContent).toContain('personnel.retry');
  app.unmount();
});

// 手机保存超时只读，不能通过再次点击重复更正。
it('结果未知时只查询，显示新取到的手机和未确认提示', async () => {
  basis.mockResolvedValue({ personId: '007', basis: 'v3' });
  save.mockClear().mockRejectedValueOnce({ code: 503 });
  const { app, host } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('draft'));
  const press = () =>
    host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  press();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.check'),
  );
  press();
  await vi.waitFor(() => expect(host.textContent).toContain('10000000003'));
  expect(host.textContent).toContain('personnelProfile.unknown');
  expect(host.textContent).not.toContain('personnelProfile.save');
  expect(save).toHaveBeenCalledTimes(1);
  app.unmount();
});
