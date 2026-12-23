// 直接挂载页面内容，保留真实查询模型与界面事件。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import RosterPanel from '../roster-panel.vue';
import { createRoster } from '../use-roster';
import { required } from './required';

// 输入通过原生表单触发，避免直接改组件变量。
function enter(root: HTMLElement, name: string, value: string) {
  const input = required(
    root.querySelector<HTMLInputElement>(`[name="${name}"]`),
  );
  input.value = value;
  input.dispatchEvent(new Event('input'));
}

// 合成记录包含不应展示的字段，验证白名单展示。
function page() {
  const row = {
    key: 'A',
    staffNo: '0007',
    name: '合***',
    cardTail: '****9999',
    status: 'BLOCKED',
  };
  const list = vi.fn().mockResolvedValue({
    items: [row],
    snapshot: 'S',
    people: 1,
    employments: 2,
    segments: 3,
    total: 21,
  });
  const caps = vi.fn().mockResolvedValue({
    items: [{ action: 'roster', objectId: 'A', until: '2099-01-01T00:00:00Z' }],
  });
  const model = createRoster(
    { PersonnelCapabilities: caps, PersonnelRoster: list },
    () => true,
    vi.fn(),
  );
  const root = document.createElement('div');
  const open = vi.fn();
  const app = createApp(RosterPanel, { model, onOpen: open });
  app.mount(root);
  return { root, list, open, app, model };
}

// 人工观察日与精确工号。
it('按工号查询、显示分项与受阻、翻页、查看并清空', async () => {
  const { root, list, open, app, model } = page();
  expect(list).not.toHaveBeenCalled();
  enter(root, 'date', '2026-12-23');
  enter(root, 'staffNo', '0007');
  required(root.querySelector('form')).dispatchEvent(new Event('submit'));
  await vi.waitFor(() => expect(root.textContent).toContain('合***'));
  expect(root.textContent).not.toContain('9999');
  expect(root.textContent).toContain('受阻');
  expect(list).toHaveBeenCalledWith(
    expect.objectContaining({ day: '2026-12-23', staffNo: '0007', page: 1 }),
  );
  // 详情只传行键和滚动位置。
  required(root.querySelector<HTMLButtonElement>('[data-detail]')).click();
  expect(open).toHaveBeenCalledWith('A', 0);
  required(root.querySelector<HTMLButtonElement>('[data-next]')).click();
  await vi.waitFor(() => expect(model.state.query?.page).toBe(2));
  expect(list).toHaveBeenLastCalledWith(
    expect.objectContaining({ snapshot: 'S', page: 2 }),
  );
  // 清除工号后立即改用同日首页，无快照。
  await nextTick();
  required(root.querySelector<HTMLButtonElement>('[data-reset]')).click();
  await vi.waitFor(() => expect(model.state.query?.page).toBe(1));
  expect(list.mock.calls.at(-1)?.[0]).not.toHaveProperty('staffNo');
  expect(list.mock.calls.at(-1)?.[0]).not.toHaveProperty('snapshot');
  app.unmount();
  model.dispose();
});
