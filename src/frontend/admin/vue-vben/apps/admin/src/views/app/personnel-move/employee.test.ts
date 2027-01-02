// 图42员工选择器只消费原名册一次，按公司日期显示有效异动。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import { rememberDaily } from '../personnel/roster-context';
import Employee from './employee.vue';

const calls = vi.hoisted(() => ({ DetailDaily: vi.fn(), ListDaily: vi.fn() }));
vi.mock('#/api', async () => ({
  ...(await import('../../../stores/personnel')),
  personnelLabel: (_group: string, key: string) => key,
  usePersonnel: () => ({ roster: calls }),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
// 保留读、选和日期判断，只替换控件外壳。
vi.mock('ant-design-vue', () => {
  const slot = { template: '<div><slot/></div>' };
  return {
    Alert: { props: ['message'], template: '<p>{{message}}</p>' },
    DatePicker: slot,
    Form: slot,
    FormItem: slot,
    Radio: slot,
    RadioGroup: slot,
  };
});
const query = {
  day: '2026-12-23',
  snapshot: 's',
  page: 3,
  filters: { store: '1' },
};
const worker = {
  key: 'k',
  fields: { name: '示例', status: 'REGULAR' },
  actions: ['secondment', 'regularize', 'transfer'],
};

// 真实挂载后等待名册详情读取完成。
async function open(regularize = false) {
  const change = vi.fn();
  const select = vi.fn();
  const app = createApp(Employee, {
    initial: 'k',
    regularize,
    onSelect: select,
    'onUpdate:kind': change,
  });
  app.component('a-card', { template: '<section><slot/></section>' });
  app.component('a-button', { template: '<button/>' });
  app.component('a-select', { template: '<div/>' });
  const host = document.createElement('div');
  app.mount(host);
  await nextTick();
  await nextTick();
  const content = host.textContent;
  app.unmount();
  return { change, content, select };
}

// 正式员工即使旧动作列表含转正，也不能选；已结束支援与未来兼岗不能提前结束。
it('按原查询读详情，只展示今天可办的类型', async () => {
  rememberDaily('move', query, 'k');
  const posts = [
    { kind: 'PART_TIME', segmentNo: 'a', from: '2026-12-24' },
    { kind: 'SECONDMENT', segmentNo: 'b', lastDay: '2026-12-22' },
  ];
  calls.DetailDaily.mockResolvedValueOnce({
    accessVersion: 'v1',
    snapshot: 's',
    items: [{ ...worker, posts }],
  });
  const { content, select } = await open();
  // 一并交出定位和权限版本，查看变动前工资时沿用。
  const source = { query: { ...query, key: 'k' }, version: 'v1' };
  const args = [expect.objectContaining({ key: 'k' }), query.day, source];
  expect(select).toHaveBeenLastCalledWith(...args);
  expect(calls.DetailDaily).toHaveBeenCalledWith({ ...query, key: 'k' });
  expect(content).toContain('TRANSFER');
  expect(content).not.toContain('PROBATION');
  expect(content).not.toContain('END_PART');
  expect(content).not.toContain('END_SUPPORT');
});

// 从转正入口进入只能预选本人试用中的工作。
it('原快照只用一次，再打开提示回名册，不自行重查', async () => {
  rememberDaily('regularize', query, 'k');
  calls.DetailDaily.mockClear();
  const row = { ...worker, fields: { status: 'PROBATION', name: '示例' } };
  calls.DetailDaily.mockResolvedValueOnce({ snapshot: 's', items: [row] });
  const first = await open(true);
  expect(first.change).toHaveBeenCalledWith('PROBATION');
  const again = await open(true);
  expect(again.content).toContain('rosterAgain');
  expect(calls.DetailDaily).toHaveBeenCalledOnce();
  expect(calls.ListDaily).not.toHaveBeenCalled();
});
