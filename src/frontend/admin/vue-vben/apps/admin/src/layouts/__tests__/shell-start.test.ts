// 新建按钮只在本人能发起事项时出现，读取失败留着可以重试。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { clearPersonnel } from '#/stores/personnel';

import ShellStart from '../shell/shell-start.vue';

const api = vi.hoisted(() => ({ read: vi.fn(), push: vi.fn() }));
vi.mock('#/api', () => ({
  personnelApi: { PersonnelCapabilities: api.read },
}));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('vue-router', () => ({ useRouter: () => ({ push: api.push }) }));

const allowed = ['/app/personnel/entry', '/app/personnel/exit'];
const actions = (...list: string[]) => ({
  items: list.map((action) => ({ action })),
});
// 下拉内容直接展开，只验有什么、点了去哪里。
vi.mock('@vben-core/shadcn-ui', () => ({
  DropdownMenu: { template: '<div><slot /></div>' },
  DropdownMenuContent: { template: '<ul><slot /></ul>' },
  DropdownMenuItem: {
    emits: ['select'],
    template: '<li @click="$emit(\'select\', $event)"><slot /></li>',
  },
  DropdownMenuTrigger: { template: '<button><slot /></button>' },
}));
// 每次挂载都等第一次读取结束。
async function show() {
  const view = mount(ShellStart, { props: { allowed } });
  await flushPromises();
  return view;
}
beforeEach(() => vi.resetAllMocks());

it('能发起才显示，菜单只有获权的事项', async () => {
  api.read.mockResolvedValue(actions('exit', 'roster'));
  const view = await show();
  expect(view.find('[data-testid=shell-start]').exists()).toBe(true);
  expect(view.findAll('li').map((row) => row.text())).toEqual([
    'osShell.start.exit',
  ]);
});

it.each([
  ['只有查看权', () => api.read.mockResolvedValue(actions('roster'))],
  ['后端回答没有权限', () => api.read.mockRejectedValue({ code: 403 })],
])('%s时不显示按钮', async (_name, prepare) => {
  prepare();
  const view = await show();
  expect(view.find('[data-testid=shell-start]').exists()).toBe(false);
});

it('点事项打开对应页面并带上要办的事', async () => {
  api.read.mockResolvedValue(actions('entry'));
  const view = await show();
  await view.get('li').trigger('click');
  expect(api.push).toHaveBeenCalledWith({
    path: '/app/personnel/entry',
    query: { kind: 'new' },
  });
});

it('没读到时按钮还在，再点一次重新读取', async () => {
  api.read.mockRejectedValueOnce({ code: 503 });
  api.read.mockResolvedValue(actions('exit'));
  const view = await show();
  expect(view.get('li').text()).toBe('osShell.start.failed');
  await view.get('li').trigger('click');
  await flushPromises();
  expect(view.get('li').text()).toBe('osShell.start.exit');
});

it('权限被收回后马上收起，迟到的旧结果不再显示', async () => {
  let finish: (value: unknown) => void = () => {};
  api.read.mockReturnValue(new Promise((resolve) => (finish = resolve)));
  const view = await show();
  clearPersonnel();
  finish(actions('entry'));
  await flushPromises();
  expect(view.find('[data-testid=shell-start]').exists()).toBe(false);
});
