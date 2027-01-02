// 在内存 DOM 运行「我的资料」，网络和外层布局由测试替代，姓名和公司均为虚构。
import { createApp, nextTick } from 'vue';

import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { clearPersonnel } from '../../../../stores/personnel';
import MyProfile from '../index.vue';

const self = vi.hoisted(() => ({ ReadMyProfile: vi.fn() }));
vi.mock('#/api', async () => {
  const { onPersonnelClear } = await import('../../../../stores/personnel');
  return {
    ...(await import('../../../../api/composables/personnel')),
    // 与正式入口一样登记失权清理。
    usePersonnel: (clear: () => void) => {
      onPersonnelClear(clear);
      return { self };
    },
  };
});
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/views/app/personnel/shared', async () => {
  const { default: PersonnelState } = await import(
    '../../personnel/shared/personnel-state.vue'
  );
  return { PersonnelState };
});

const root = document.createElement('div');
let app: ReturnType<typeof createApp>;
// 不返回模拟函数，否则会被当成清理函数再调用一次。
beforeEach(() => {
  self.ReadMyProfile.mockReset();
});
afterEach(() => app.unmount());

// 等待读取和重新渲染都完成。
async function settle() {
  for (let i = 0; i < 4; i++) await nextTick();
}

// 挂载页面，平台按钮只保留内容，卡片用真实的公共部件。
async function render() {
  app = createApp(MyProfile);
  app.component('AButton', { template: '<button><slot /></button>' });
  app.mount(root);
  await settle();
}

const job = {
  company: '模拟甲公司',
  staffNo: 'MA0006',
  department: '前厅',
  store: '模拟一店',
  position: '服务员',
  supervisor: '模拟店长戊',
  relation: '全职',
  status: '已转正',
  hiredOn: '2026-03-01',
};

it('两份工作分组显示，请求不带任何人员条件', async () => {
  self.ReadMyProfile.mockResolvedValue({
    linked: true,
    name: '模拟员工己',
    jobs: [job, { ...job, company: '模拟乙公司', supervisor: '' }],
  });
  await render();
  expect(self.ReadMyProfile.mock.calls).toEqual([[{}]]);
  expect(root.textContent).toContain('模拟员工己');
  // 第一张写姓名，后面按公司分组，一家一张。
  const [person, ...cards] = root.querySelectorAll('section');
  expect(person?.querySelector('h2')?.textContent).toBe('模拟员工己');
  expect(cards.map((card) => card.querySelector('h2')?.textContent)).toEqual([
    '模拟甲公司',
    '模拟乙公司',
  ]);
  // 每一项都来自返回值，没有上级时不显示这一行。
  for (const value of Object.values(job).slice(1))
    expect(cards[0]?.textContent).toContain(value);
  expect(cards[1]?.textContent).not.toContain('myProfile.supervisor');
});

it('没有关联档案与没有在职工作分别说明', async () => {
  self.ReadMyProfile.mockResolvedValue({ linked: false, name: '', jobs: [] });
  await render();
  expect(root.textContent).toContain('myProfile.unlinked');
  app.unmount();
  self.ReadMyProfile.mockResolvedValue({ linked: true, name: '模拟员工己' });
  await render();
  expect(root.textContent).toContain('模拟员工己');
  expect(root.textContent).toContain('myProfile.noJob');
  expect(root.textContent).not.toContain('myProfile.unlinked');
});

it('读取失败不能当成没有档案，重试后正常显示', async () => {
  self.ReadMyProfile.mockRejectedValueOnce({ code: 503 });
  await render();
  expect(root.textContent).toContain('personnel.failed');
  expect(root.textContent).not.toContain('myProfile.unlinked');
  self.ReadMyProfile.mockResolvedValue({
    linked: true,
    name: '模拟员工己',
    jobs: [job],
  });
  root.querySelector('button')?.click();
  await settle();
  expect(root.textContent).toContain('MA0006');
});

it('待入职账号被拒绝时说明原因', async () => {
  self.ReadMyProfile.mockRejectedValue({ code: 403 });
  await render();
  expect(root.textContent).toContain('myProfile.denied');
});

it('登录或权限变化后立刻撤下资料', async () => {
  self.ReadMyProfile.mockResolvedValue({
    linked: true,
    name: '模拟员工己',
    jobs: [job],
  });
  await render();
  clearPersonnel();
  await settle();
  expect(root.textContent).not.toContain('模拟员工己');
  expect(root.textContent).not.toContain('MA0006');
  expect(root.textContent).toContain('myProfile.expired');
});
