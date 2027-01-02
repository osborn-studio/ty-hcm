// 地址带来的入口：顶栏「新建」和今日页的单号。替换表格和网络边界，只看打开什么、何时去掉参数。
import type { EntryRow } from './list';

import { createApp, nextTick, reactive } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import EntryList from './index.vue';

const port = vi.hoisted(() => ({
  caps: vi.fn(),
  clear: vi.fn(),
  grid: vi.fn(),
  query: vi.fn(),
  reload: vi.fn(),
  replace: vi.fn(),
  route: {} as Record<string, unknown>,
  rows: [] as unknown[],
  scopes: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => port.route,
  useRouter: () => ({ replace: port.replace }),
}));
vi.mock('ant-design-vue', () => ({ notification: { info: vi.fn() } }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('./entry-filters.vue', () => ({ default: { template: '<div />' } }));
// 弹层只露出收到的动作和单号，关闭和完成由按钮触发。
vi.mock('./entry-action.vue', () => ({
  default: {
    props: ['action', 'row'],
    template:
      '<p class="action">{{ action }} {{ row.caseId }}<button class="action-close" @click="$emit(`close`)" /></p>',
  },
}));
vi.mock('./entry-detail.vue', () => ({
  default: {
    props: ['allow', 'drawer', 'row', 'version'],
    template:
      '<div class="detail" :data-drawer="drawer" :data-version="version">{{ row.caseId }}：{{ allow(row).join() }}<button class="detail-close" @click="$emit(`close`)" /><button class="detail-act" @click="$emit(`act`, `TAKE_OVER`, row)" /></div>',
  },
}));
vi.mock('./issue-drawer.vue', () => ({
  default: {
    template:
      '<div class="issue"><button class="issue-close" @click="$emit(`close`)" /><button class="issue-view" @click="$emit(`view`, `09`)" /></div>',
  },
}));
vi.mock('./proxy/index.vue', () => ({ default: { template: '<div />' } }));
vi.mock('./rehire/index.vue', () => ({ default: { template: '<div />' } }));
// 表格只画出行内动作，行由测试放入。
vi.mock('#/adapter/vxe-table', () => ({
  useVbenVxeGrid: (options: object) => {
    port.grid(options);
    return [
      {
        setup: () => ({ port }),
        template:
          '<div><div v-for="row in port.rows"><slot name="actions" :row="row" /></div></div>',
      },
      {
        setGridOptions: vi.fn(),
        reload: port.reload,
        grid: { remove: vi.fn() },
      },
    ];
  },
}));
vi.mock('#/api', () => ({
  // 发起资格单独取，被拒时不影响清单。
  personnelApi: { PersonnelCapabilities: port.caps },
  usePersonnel: (clear: () => void) => {
    port.clear(clear);
    return {
      entry: { ListPersonnelEntries: port.query, ListEntryPosts: port.scopes },
      roster: {},
    };
  },
  personnelFailure: (error: { code: number }) => error.code,
  personnelMessage: () => '读取未成功',
  personnelPaging: (page: object) => page,
}));
vi.mock('#/views/app/personnel/shared', () => ({
  personnelGrid: (_columns: unknown, load: unknown) => ({ load }),
  PersonnelList: {
    template: '<section class="list"><slot name="actions"/><slot/></section>',
  },
  PersonnelState: { template: '<div />' },
  PersonnelTag: { template: '<div />' },
}));

const rows: EntryRow[] = [
  { caseId: '01', actions: ['VIEW', 'TAKE_OVER'] },
  { caseId: '02', actions: ['VIEW'] },
];

beforeEach(() => {
  vi.clearAllMocks();
  port.rows = reactive(rows.map((row) => ({ ...row })));
  port.route = reactive({ name: 'PersonnelEntry', query: {} });
  port.replace.mockImplementation(() => {
    port.route.query = {};
  });
  port.caps.mockResolvedValue({ items: [{ action: 'entry' }] });
  port.query.mockResolvedValue({ items: rows, total: '2', snapshot: '一' });
  port.scopes.mockResolvedValue({
    scopes: [
      {
        company: '甲',
        companyName: '甲公司',
        editable: ['company'],
        store: '1',
        storeName: '甲店',
      },
    ],
  });
});

// 挂载后由测试决定何时读到清单。
function mount(query: Record<string, string> = {}) {
  port.route.query = query;
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp(EntryList);
  app.component('AButton', { template: '<button><slot/></button>' });
  app.mount(host);
  const load = port.grid.mock.calls[0]?.[0].gridOptions.load;
  port.reload.mockImplementation(() => read());
  // 读取一页清单，等页面更新完再返回。
  async function read() {
    await load({ paging: { page: 1, pageSize: 20 } });
    await nextTick();
  }
  const find = (css: string) => host.querySelector<HTMLElement>(css);
  // 点击替身里的按钮。
  async function click(css: string) {
    find(css)?.click();
    await nextTick();
  }
  const close = () => {
    app.unmount();
    host.remove();
  };
  return { click, close, find, read };
}

// 参数先到，权限和公司门店随清单一起到。
it('顶栏新建读到权限后打开发起，关闭后去掉参数', async () => {
  const page = mount({ kind: 'new' });
  expect(page.find('.issue')).toBeNull();
  await page.read();
  expect(page.find('.issue')).not.toBeNull();
  expect(port.replace).not.toHaveBeenCalled();
  await page.click('.issue-close');
  expect(page.find('.issue')).toBeNull();
  expect(port.replace).toHaveBeenCalledWith({ name: 'PersonnelEntry' });
  // 只用一次，之后重新读清单不再自动打开。
  await page.read();
  expect(page.find('.issue')).toBeNull();
  page.close();
});

// 顶栏一直在，停在本页也能再点。
it('已经停在入职页时再点新建仍能打开', async () => {
  const page = mount();
  await page.read();
  expect(page.find('.issue')).toBeNull();
  for (let n = 0; n < 2; n++) {
    port.route.query = { kind: 'new' };
    await nextTick();
    await nextTick();
    expect(page.find('.issue')).not.toBeNull();
    await page.click('.issue-close');
    expect(page.find('.issue')).toBeNull();
  }
  page.close();
});

// 没有发起权限，或者有权限但没有可填的公司门店，都只停在清单。
it.each(['没有入职权限', '没有可填的门店'])('%s时只停在清单', async (why) => {
  if (why === '没有入职权限') port.caps.mockResolvedValue({ items: [] });
  else port.scopes.mockResolvedValue({ scopes: [] });
  const page = mount({ kind: 'new' });
  await page.read();
  expect(page.find('.issue')).toBeNull();
  expect(page.find('.list')).not.toBeNull();
  page.close();
});

// 第一次没读到时不算用过，重试成功照常打开。
it('清单读取失败后重试仍能打开发起', async () => {
  const page = mount({ kind: 'new' });
  port.query.mockRejectedValueOnce({ code: 503 });
  await page.read();
  expect(page.find('.issue')).toBeNull();
  await page.read();
  expect(page.find('.issue')).not.toBeNull();
  page.close();
});

// 今日页带来的动作仍在这一行里才直接办。
it('单号命中且动作还在时直接办理，关闭后去掉参数', async () => {
  const page = mount({ caseId: '01', action: 'TAKE_OVER' });
  await page.read();
  expect(page.find('.action')?.textContent).toContain('TAKE_OVER 01');
  expect(page.find('.detail')).toBeNull();
  await page.click('.action-close');
  expect(port.replace).toHaveBeenCalledWith({ name: 'PersonnelEntry' });
  page.close();
});

// 动作已经没有，或只是查看，都打开详情。
it.each(['TAKE_OVER', 'VIEW', undefined])(
  '单号命中但动作 %s 不能直接办时只看详情',
  async (action) => {
    const page = mount({ caseId: '02', ...(action && { action }) });
    await page.read();
    expect(page.find('.action')).toBeNull();
    expect(page.find('.detail')?.textContent).toContain('02：VIEW');
    await page.click('.detail-close');
    expect(port.replace).toHaveBeenCalledOnce();
    page.close();
  },
);

// 不拿地址里的单号直接去读资料。
it('清单里没有这张单时停在清单', async () => {
  const page = mount({ caseId: '77', action: 'VIEW' });
  await page.read();
  expect(page.find('.detail')).toBeNull();
  expect(page.find('.action')).toBeNull();
  // 后来的清单里即使出现，也不再自动打开。
  port.query.mockResolvedValue({
    items: [{ caseId: '77', actions: ['VIEW'] }],
  });
  await page.read();
  expect(page.find('.detail')).toBeNull();
  page.close();
});

// 详情占满页面，清单留在后面，关掉后回到原来的按钮。
it('查看时隐藏清单，关闭后焦点回到原来的查看按钮', async () => {
  const page = mount();
  await page.read();
  await page.click('[data-view="02"]');
  expect(page.find('.detail')?.textContent).toContain('02');
  expect(page.find('.list')?.style.display).toBe('none');
  await page.click('.detail-close');
  await nextTick();
  expect(page.find('.list')?.style.display).toBe('');
  expect(document.activeElement).toBe(page.find('[data-view="02"]'));
  expect(port.replace).not.toHaveBeenCalled();
  page.close();
});

// 详情里办完一步后清单重读，详情跟着换成最新的动作。
it('详情开着时随清单更新动作，移出当前页后不再给动作', async () => {
  const page = mount();
  await page.read();
  await page.click('[data-view="01"]');
  const before = Number(page.find('.detail')?.dataset.version);
  await page.click('.detail-act');
  expect(page.find('.action')?.textContent).toContain('TAKE_OVER 01');
  port.query.mockResolvedValue({
    items: [{ caseId: '01', actions: ['VIEW'] }],
  });
  await page.read();
  expect(page.find('.detail')?.textContent).toBe('01：VIEW');
  expect(Number(page.find('.detail')?.dataset.version)).toBe(before + 1);
  port.query.mockResolvedValue({ items: [] });
  await page.read();
  expect(page.find('.detail')?.textContent).toBe('01：');
  page.close();
});

// 发起草稿不能因为看原单丢掉，也不能在原单里另办一件事。
it('发起时看原单用侧栏打开，草稿和清单都在，不给动作', async () => {
  port.query.mockResolvedValue({
    items: [{ caseId: '09', actions: ['VIEW', 'TAKE_OVER'] }],
  });
  const page = mount({ kind: 'new' });
  await page.read();
  await page.click('.issue-view');
  expect(page.find('.issue')).not.toBeNull();
  expect(page.find('.detail')?.dataset.drawer).toBe('true');
  expect(page.find('.detail')?.textContent).toBe('09：');
  expect(page.find('.list')?.style.display).toBe('');
  // 关掉原单时发起还开着，参数要留到发起也关掉。
  await page.click('.detail-close');
  expect(port.replace).not.toHaveBeenCalled();
  await page.click('.issue-close');
  expect(port.replace).toHaveBeenCalledOnce();
  page.close();
});
