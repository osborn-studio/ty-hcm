// 合成查询和页签通过真实组件事件交付，不依赖后台。
import { createApp, h, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import { personnelGrid } from '../personnel-grid';
import PersonnelList from '../personnel-list.vue';
import PersonnelQuery from '../personnel-query.vue';

// 替代框架外壳，保留实际插槽及表单参数。
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
const form = vi.hoisted(() => ({
  resetForm: vi.fn(),
  getValues: vi.fn().mockResolvedValue({}),
}));
// 捕获页面提交给注册表单的选项。
const options = vi.hoisted(() => vi.fn());
vi.mock('../../../../../adapter/form', () => ({
  useVbenForm: (props: object) => {
    options(props);
    return [{ template: '<form />' }, form];
  },
}));

// 页签通过键盘可达的原生按钮触发，插槽沿用页面给出的顺序。
it('步骤、查询、页签、列表按顺序展示，切换交给业务页', async () => {
  const change = vi.fn();
  const host = document.createElement('div');
  const app = listApp(change);
  app.mount(host);
  expect(host.textContent?.replaceAll(/\s/g, '')).toBe(
    '步骤条件在职待入职名单',
  );
  host.querySelectorAll('button')[1]?.click();
  await nextTick();
  expect(change).toHaveBeenCalledWith('B');
  app.unmount();
});

// 按真实插槽顺序构造合成列表。
function listApp(change: () => void) {
  return createApp({
    render: () =>
      h(
        PersonnelList,
        {
          tabs: [
            { key: 'A', label: '在职' },
            { key: 'B', label: '待入职' },
          ],
          // 页签变更事件与实际列表绑定一致。
          active: 'A',
          'onUpdate:active': change,
        },
        { steps: () => '步骤', query: () => '条件', default: () => '名单' },
      ),
  });
}

// 查询条件可重置并重新提交。
it('三列查询区提交与重置', async () => {
  const search = vi.fn();
  const app = createApp(PersonnelQuery, { schema: [], onSearch: search });
  app.mount(document.createElement('div'));
  const props = options.mock.calls.at(-1)?.[0];
  expect(props.wrapperClass).toContain('grid-cols-3');
  await props.handleSubmit({ keyword: '0007' });
  expect(search).toHaveBeenCalledWith({ keyword: '0007' });
  await props.handleReset();
  expect(form.resetForm).toHaveBeenCalledOnce();
  expect(search).toHaveBeenLastCalledWith({});
  app.unmount();
});

// 手机先收起条件，收起后仍写明正在用几个条件。
it('查询条件可展开收起，写明已用几项', async () => {
  const host = document.createElement('div');
  const app = createApp(PersonnelQuery, { schema: [] });
  app.mount(host);
  const toggle = host.querySelector('button') as HTMLElement;
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(host.textContent).not.toContain('personnel.filtersUsed');
  // 空数组和空文字都不算条件。
  const props = options.mock.calls.at(-1)?.[0];
  props.handleSubmit({ dates: [], keyword: '甲', waiting: '' });
  toggle.click();
  await nextTick();
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  expect(toggle.textContent).toContain('personnel.filtersUsed');
  app.unmount();
});

// Vxe 代理只发显式分页，保留界面工具顺序。
it('默认20条，使用代理分页，最大100条', async () => {
  const load = vi.fn().mockResolvedValue({ items: [], total: 0 });
  const grid = personnelGrid([], load);
  expect(grid.pagerConfig.pageSize).toBe(20);
  expect(Math.max(...grid.pagerConfig.pageSizes)).toBe(100);
  // 从第三页发起查询，验证分页转换。
  await grid.proxyConfig.ajax.query({ page: { currentPage: 3, pageSize: 50 } });
  expect(load).toHaveBeenCalledWith(
    expect.objectContaining({ paging: { page: 3, pageSize: 50 } }),
  );
  expect(grid.toolbarConfig).toMatchObject({
    refresh: true,
    zoom: true,
    custom: true,
  });
});
