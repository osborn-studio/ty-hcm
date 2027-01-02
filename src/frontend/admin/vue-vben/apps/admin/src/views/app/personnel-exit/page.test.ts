// 图45、46的列表与办理页面切换，网络只使用合成的原稿。
import { createApp, nextTick, reactive } from 'vue';

import { expect, it, vi } from 'vitest';

import ExitPage from './index.vue';

const port = vi.hoisted(() => ({
  read: vi.fn(),
  clear: vi.fn(),
  replace: vi.fn(),
  reload: vi.fn(), // 列表刷新后的最新授权行
}));
const route = reactive<{
  fullPath: string;
  name: string;
  query: Record<string, string>;
}>({ fullPath: '/app/personnel/exit', name: 'PersonnelExit', query: {} });
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ replace: port.replace }),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('#/api', () => ({
  usePersonnel: (clear: () => void) => {
    port.clear(clear);
    return { approval: { ReadPersonnelPageCompare: port.read } };
  },
  personnelMessage: () => '读取失败',
}));
// 替换子视图，保留入口动作分派和授权回读。
vi.mock('./exit-list.vue', () => ({
  default: {
    data: () => ({
      row: {
        caseId: '1',
        revisionId: '02',
        revisionNo: '3',
        version: '4',
        actions: ['EDIT', 'FOLLOWUP'],
        handover: '6/7', // 办结前
      },
    }),
    methods: { reload: () => port.reload() },
    template:
      "<div><button @click=\"$emit('open','EDIT',row)\">列表</button><button class='follow' @click=\"$emit('open','FOLLOWUP',row)\">交接</button></div>",
  },
}));
vi.mock('./editor.vue', () => ({
  default: {
    props: ['initial', 'original'],
    template:
      '<p @click="$emit(\'close\')">办理{{initial}}{{original?.explanation}}<b v-if="initial === undefined && !original">自己选人</b></p>',
  },
}));
vi.mock('./action-dialog.vue', () => ({ default: { template: '<div />' } }));
vi.mock('./exit-detail.vue', () => ({
  default: {
    props: ['row'],
    template:
      "<button class='refresh' @click=\"$emit('refresh')\">{{row.handover}}</button>",
  },
}));

// 入口只交给办理页随机键，清场后移除。
it('花名册带入一次性原行，失权后关闭办理', async () => {
  route.query = { kind: 'exit', key: 'opaque' };
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  await nextTick();
  expect(host.textContent).toContain('办理opaque');
  port.clear.mock.calls.at(-1)?.[0]();
  await nextTick();
  expect(host.textContent).not.toContain('办理');
  app.unmount();
});

// 不通过地址传姓名和工号。
it('继续填写用原修订定位取稿，页面回填获权说明', async () => {
  route.query = {};
  const employee = { employmentNo: '007' };
  port.read.mockResolvedValue({
    employee,
    draft: { exit: { employmentNo: '007', explanation: '合成原因' } },
  });
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  host.querySelector('button')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('办理合成原因'));
  expect(port.read).toHaveBeenCalledWith({
    caseId: '1',
    revisionId: '02',
    revisionNo: '3',
    expectedVersion: '4',
  });
  app.unmount();
});

// 同窗跳转受 Vben 页面过渡托管，片段根会让离场完成回调丢失。
it('从名册进入离职编辑及退出时保持同一个可过渡根节点', async () => {
  route.query = { kind: 'exit', key: 'once' };
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  const root = host.firstElementChild;
  expect(host.childElementCount).toBe(1);
  expect(root?.textContent).toContain('办理once');
  port.clear.mock.calls.at(-1)?.[0]();
  await nextTick();
  expect(host.firstElementChild).toBe(root);
  expect(root?.textContent).toContain('列表');
  app.unmount();
});

// 按外壳的过渡和缓存方式切页。只数元素看不出并列注释，必须走完一次离场。
it('同窗离开离职页后名册正文能显示', async () => {
  route.query = {};
  const current = reactive({ page: 'ExitPage' });
  const host = document.createElement('div');
  const app = createApp({
    components: { ExitPage, Roster: { template: '<div>名册正文</div>' } },
    setup: () => ({ current }),
    template:
      '<Transition appear mode="out-in" name="fade-slide"><KeepAlive><component :is="current.page" :key="current.page" /></KeepAlive></Transition>',
  });
  app.mount(host);
  await nextTick();
  expect(host.textContent).toContain('列表');
  // 离场未收尾时外壳一直显示占位，名册不会出现。
  current.page = 'Roster';
  await vi.waitFor(() => expect(host.textContent).toContain('名册正文'));
  app.unmount();
});

// 详情与列表使用同一已授权回包，不能只更新抽屉下方的七项。
it('交接最后一项办结后当前抽屉总数回读，原行不再可见时关闭', async () => {
  route.query = {};
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  host.querySelector<HTMLButtonElement>('.follow')?.click();
  await nextTick();
  expect(host.textContent).toContain('6/7');
  port.reload
    .mockResolvedValueOnce([
      { caseId: '1', revisionId: '02', actions: ['FOLLOWUP'], handover: '7/7' },
    ])
    .mockResolvedValueOnce([]);
  host.querySelector<HTMLButtonElement>('.refresh')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('7/7'));
  host.querySelector<HTMLButtonElement>('.refresh')?.click();
  await vi.waitFor(() => expect(host.querySelector('.refresh')).toBeNull());
  app.unmount();
});

// 顶栏「新建」不带行键，直接选人。带了键但已失效时仍提示回花名册。
it('顶栏新建直接打开选人办理，关闭后去掉参数，再点还能打开', async () => {
  route.query = { kind: 'exit' };
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  await nextTick();
  expect(host.textContent).toContain('自己选人');
  host.querySelector('p')?.click();
  await nextTick();
  expect(host.textContent).not.toContain('自己选人');
  expect(port.replace).toHaveBeenLastCalledWith({ name: 'PersonnelExit' });
  // 已经停在清单时再点一次。
  route.query = {};
  await nextTick();
  route.query = { kind: 'exit' };
  await nextTick();
  expect(host.textContent).toContain('自己选人');
  app.unmount();
});

// 今日页带单号进来，只打开清单里读到的那张，动作没有了就只看详情。
it('带单号进来直接打开那张单，清单里没有就停在清单', async () => {
  const row = { caseId: '1', actions: ['FOLLOWUP'], handover: '6/7' };
  port.reload.mockClear().mockResolvedValue([row]);
  route.query = { action: 'FOLLOWUP', caseId: '1' };
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  await vi.waitFor(() =>
    expect(host.querySelector('.refresh')?.textContent).toBe('6/7'),
  );
  app.unmount();
  route.query = { action: 'FOLLOWUP', caseId: '2' };
  const other = createApp(ExitPage);
  other.mount(host);
  await vi.waitFor(() => expect(port.reload).toHaveBeenCalledTimes(2));
  await nextTick();
  expect(host.querySelector('.refresh')).toBeNull();
  other.unmount();
  route.query = {};
});

// 根节点前有注释时页面变成片段，离开后下一页会空白。
it('页面只有一个根节点，连注释也不放在外面', async () => {
  route.query = {};
  const host = document.createElement('div');
  const app = createApp(ExitPage);
  app.mount(host);
  expect(host.childNodes).toHaveLength(1);
  app.unmount();
});
