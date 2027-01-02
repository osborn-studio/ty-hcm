// 旧档核对：上传前再看一遍原来的工作，核准后按原安排发起。
import { createApp } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import OldStaff from './old-staff.vue';

// 只替换接口、表单和上传控件，办理步骤用页面自己的。
const entry = vi.hoisted(() => ({
  IssuePersonnelEntry: vi.fn(),
  ListOldStaff: vi.fn(),
  PrepareOldStaff: vi.fn(),
  UploadOldStaff: vi.fn(),
  ViewOldStaff: vi.fn(),
}));
const validate = vi.hoisted(() => vi.fn());
vi.mock('#/api', () => ({
  personnelFailure: () => 'network',
  personnelMessage: () => '没有读到',
  personnelPaging: (value: object) => value,
  usePersonnel: () => ({ entry }),
}));
vi.mock('@vben/locales', () => import('../intake/__tests__/zh'));
vi.mock('ant-design-vue', () => ({ notification: { success: vi.fn() } }));
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelUpload: { props: ['label'], template: '<i>{{label}}</i>' },
}));
vi.mock('../entry-fields.vue', async () => {
  const { defineComponent, h } = await import('vue');
  return {
    default: defineComponent({
      emits: ['change'],
      // 交出虚构的原任职情况，再由页面自己核对日期。
      setup(_, { emit, expose }) {
        expose({ validate });
        const values = {
          formerName: '合成旧名',
          from: '2020-01-01',
          lastDay: '2025-06-30',
          number: '000123',
          store: '01',
        };
        return () =>
          h('button', { onClick: () => emit('change', values) }, '填好');
      },
    }),
  };
});

// 挂载后把用到的控件换成最简单的标签。
function mount() {
  const host = document.createElement('div');
  const app = createApp(OldStaff, {
    directory: { stores: [{ value: '01', label: '一店', company: 'c1' }] },
    prepare: async () => ({ terms: { company: 'c1', start: '2027-01-05' } }),
  });
  app.component('AButton', { template: '<button><slot/></button>' });
  app.component('APopconfirm', {
    props: ['title'],
    template: '<div>{{title}}<slot/></div>',
  });
  app.mount(host);
  return { app, host };
}

// 按界面上的字找按钮。
function press(host: Element, name: string) {
  [...host.querySelectorAll('button')]
    .find((item) => item.textContent?.trim() === name)
    ?.click();
}

// 每条测试都从表单合格开始。
beforeEach(() => {
  validate.mockResolvedValue({ valid: true });
});

// 填完先列出原来的工作要点，核对后才上传依据。
it('上传依据前再核对一遍原来的工作', async () => {
  const { app, host } = mount();
  press(host, '填写原任职情况');
  await vi.waitFor(() => expect(host.textContent).toContain('填好'));
  press(host, '填好');
  press(host, '上传原公司名册依据');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('上传前再核对一遍原来的工作'),
  );
  const facts = host.querySelector('dl')?.textContent ?? '';
  for (const part of ['合成旧名', '000123', '一店', '2020-01-01', '2025-06-30'])
    expect(facts).toContain(part);
  expect(host.textContent).toContain('原公司名册依据 1');
  app.unmount();
});

// 每条先写原来的姓名、工号和门店，再给这一条能办的事。
it('核对进度列出原来的工作要点和一个动作', async () => {
  entry.ListOldStaff.mockResolvedValue({
    items: [
      {
        revisionId: '1',
        state: 'PASS',
        name: '合成甲',
        formerName: '合成旧名',
        number: '000123',
        storeName: '一店',
        from: '2020-01-01',
      },
      { revisionId: '2', state: 'RETURNED', name: '合成乙', number: '000124' },
    ],
    total: 2,
  });
  const { app, host } = mount();
  press(host, '查看核对进度');
  await vi.waitFor(() => expect(host.querySelectorAll('li')).toHaveLength(2));
  const [first, second] = [...host.querySelectorAll('li')];
  for (const part of ['合成甲', '合成旧名', '000123', '一店', '原工号已核准'])
    expect(first?.textContent).toContain(part);
  expect(first?.textContent).toContain('按原安排发起入职');
  expect(first?.querySelector('.os-status-good')).not.toBeNull();
  expect(second?.querySelector('.os-status-bad')?.textContent).toContain(
    '已退回，请补充证明',
  );
  expect(second?.textContent).toContain('补交证明');
  app.unmount();
});

// 一条都没有时明说，不留空白。
it('没有经办过的核对时写明', async () => {
  entry.ListOldStaff.mockResolvedValue({ items: [], total: 0 });
  const { app, host } = mount();
  press(host, '查看核对进度');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('还没有经办的原工号核对'),
  );
  app.unmount();
});
