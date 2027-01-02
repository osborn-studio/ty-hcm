// 两人同时修改时只列不一样的字段，选哪一版由当事人决定。
import { mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vitest';

import OsConflict from '../os-conflict.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));

// 弹窗挂在页面最外层，直接从文档里找。
function open(rows: object[]) {
  return mount(OsConflict, {
    attachTo: document.body,
    props: { open: true, by: '同事甲', rows } as any,
  });
}
// 每条用例结束都清掉弹窗，避免影响下一条。
afterEach(() => {
  document.body.innerHTML = '';
});

it('只列不一样的字段，三个去向各有按钮', async () => {
  const view = open([
    { label: '岗位', theirs: '店长', mine: '副店长' },
    { label: '门店', theirs: '一店', mine: '一店' },
  ]);
  await vi.waitFor(() => expect(document.body.textContent).toContain('副店长'));
  const text = document.body.textContent ?? '';
  expect(text).toContain('os.conflict.title:同事甲');
  expect(text).not.toContain('一店');
  const click = (id: string) =>
    document.querySelector<HTMLElement>(`[data-testid=${id}]`)?.click();
  click('conflict-theirs');
  click('conflict-mine');
  click('conflict-later');
  // 三个按钮各发一次，不自动替人选。
  expect(view.emitted('theirs')).toHaveLength(1);
  expect(view.emitted('mine')).toHaveLength(1);
  expect(view.emitted('later')).toHaveLength(1);
  view.unmount();
});
