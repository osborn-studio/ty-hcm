// 本人可办事项的写法：读取中有说法，按钮说清看哪一件，单据编码不直接显示。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import MyAccess from '../my-access.vue';

const api = vi.hoisted(() => ({ ListMyAccess: vi.fn(), UseAccess: vi.fn() }));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
// 带上传入的名称，核对按钮读出来是哪一件。
vi.mock('@vben/locales', () => ({
  $t: (key: string, args?: { name?: string }) =>
    [key, args?.name].filter(Boolean).join(' '),
  useI18n: () => ({ t: (key: string) => key }),
}));

const row = { id: 'a', title: '甲店排班', day: '2026-09-01', state: 'ready' };
const file = { ...row, id: 'b', title: '出勤明细', download: true, state: '' };
beforeEach(() => {
  vi.resetAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('6');
  api.ListMyAccess.mockResolvedValue({ cases: [row, file], total: '2' });
});
afterEach(() => bookEpoch.logout());

it('读取中先说正在读取，读到后列成清单', async () => {
  const view = mount(MyAccess);
  await view.vm.$nextTick();
  expect(view.text()).toContain('os.state.loading');
  await flushPromises();
  expect(view.text()).not.toContain('os.state.loading');
  const cases = view.findAll('li[data-testid=my-case]');
  expect(cases).toHaveLength(2);
  view.unmount();
});

// 清单里有几件时，按钮名字要带上标题。
it('按钮读出来能分清是哪一件，编码状态写待核对', async () => {
  const view = mount(MyAccess);
  await flushPromises();
  expect(view.get('[data-testid=use-case]').attributes('aria-label')).toBe(
    'osAccess.my.useOne 甲店排班',
  );
  expect(view.get('[data-testid=download-case]').attributes('aria-label')).toBe(
    'osAccess.my.fetchOne 出勤明细',
  );
  expect(view.text()).toContain('hcm.personal.pending');
  expect(view.text()).not.toContain('ready');
  view.unmount();
});

// 先成功再失败，旧清单要一起清掉。
it('读取失败立即读出来，旧清单不留在页面上', async () => {
  api.ListMyAccess.mockRejectedValueOnce({ code: 500 });
  const view = mount(MyAccess);
  await flushPromises();
  expect(view.get('[role=alert]').text()).toContain('failed');
  expect(view.find('[data-testid=my-case]').exists()).toBe(false);
  expect(view.text()).not.toContain('empty');
  view.unmount();
});
