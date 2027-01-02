// 挂载真实详情抽屉，验证无权标题移除及办理参数。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import DetailDrawer from '../../detail-drawer.vue';
import { takeDaily } from '../../roster-context';

// 只替换外围路由、网络和窗口。
const view = vi.hoisted(() => vi.fn()); // 原件读取
const ack = vi.hoisted(() => vi.fn()); // 展示确认
const lookup = vi.hoisted(() => vi.fn());
const reveal = vi.hoisted(() => vi.fn()); // 点「查看」取完整内容
const refresh = vi.fn(); // 快照失效时重新定位名单
const push = vi.hoisted(() => vi.fn());
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    { template: '<div><slot name="extra"/><slot/><slot name="footer"/></div>' },
    { open: vi.fn(), close: vi.fn() },
  ],
}));
vi.mock('#/api', () => ({
  onPersonnelClear: vi.fn(), // 模拟跨页面清场注册
  usePersonnel: () => ({
    roster: { DetailDaily: lookup, RevealDaily: reveal },
    verify: { ViewEntryMaterial: view, AckEntryMaterialView: ack },
  }),
  personnelFailure: (e: { code: number }) => e.code,
}));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
vi.mock('../../shared', async () => {
  const masked = await import('../../shared/personnel-masked.vue');
  return {
    PersonnelMasked: masked.default,
    PersonnelPhoto: {
      props: ['label', 'read', 'shown'],
      template:
        '<button class="photo" @click="read().then(reply=>shown(reply.readKey))">{{label}}</button>',
    },
    PersonnelTag: { template: '<span/>' },
    PersonnelHistory: { template: '<div/>' },
    PersonnelState: {
      props: ['state', 'message'],
      template:
        '<section><slot v-if="state===\'ready\'"/>{{ message }}</section>',
    },
  };
});

// 所有敏感资料均省略，服务端只允许本公司办理离职。
function mount() {
  const query = { key: 'selected', snapshot: 's', day: '2026-12-28' };
  const app = createApp(DetailDrawer, {
    query,
    today: query.day,
    onRefresh: refresh,
  });
  const controls =
    'a-button a-space a-tag a-dropdown a-menu a-menu-item a-tab-pane a-popconfirm';
  for (const name of controls.split(' ')) {
    app.component(name, {
      template:
        name === 'a-button' ? '<button><slot/></button>' : '<div><slot/></div>',
    });
  }
  // 页签只保留切换动作，固定切到另一家公司。
  app.component('a-tabs', {
    emits: ['change'],
    template: "<div data-tabs @click=\"$emit('change', 'other')\"/>",
  });
  const host = document.createElement('div');
  app.mount(host);
  return { app, host, query };
}

// 断言最终渲染结果，不能依靠样式遮挡无权区域。
it('无权卡证工资和备注连标题都没有，办理只传名册定位', async () => {
  const item = {
    key: 'selected',
    fields: { name: '示例甲', staffNo: '0007' },
    actions: ['exit'],
  };
  lookup.mockResolvedValueOnce({ snapshot: 's', items: [item] });
  const { host, app, query } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('示例甲'));
  expect(lookup).toHaveBeenCalledWith(query);
  expect(host.textContent).not.toContain('personnelDetail.pay');
  expect(host.textContent).not.toContain('personnelDetail.note');
  expect(host.textContent).not.toContain('personnelDetail.move');
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  expect(push).toHaveBeenCalledWith({
    name: 'PersonnelExit',
    query: { kind: 'exit', key: 'selected' },
  });
  // 网址不带查询条件，内存中保留选中行的原查询。
  expect(takeDaily('exit', 'selected')).toEqual(query);
  app.unmount();
});

// 卡证只有提示时仍显示在对应资料区，缺失和已清除分开提醒。
it('仅显示获权的证件待补、工资卡已清除和资料修改入口', async () => {
  const fields = { 'identity.missing': 'true', 'bank.clearedOn': '2026-10-01' };
  const item = {
    key: 'selected',
    fields,
    actions: ['requestCard', 'requestIdentity'],
  };
  lookup.mockResolvedValueOnce({ snapshot: 's', items: [item] });
  const { host, app } = mount();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelDetail.missingId'),
  );
  expect(host.textContent).toContain('personnelDetail.cleared');
  expect(host.textContent).toContain('2026-10-01');
  expect(host.textContent).toContain('personnelDetail.changeCard');
  expect(host.textContent).toContain('personnelDetail.changeIdentity');
  expect(host.textContent).not.toContain('personnelDetail.changePhone');
  app.unmount();
});

// 当前受控原件的定位。
const target = { caseId: '0001', assetId: '0002', edition: '3' };

// 照片按需读取，授权和展示回执均带原始查询条件。
it('点击照片后才读取，已显示时回传本次查阅凭据', async () => {
  const photoTargets = [{ ...target, category: 'ID_FRONT' }];
  lookup.mockResolvedValueOnce({
    snapshot: 's',
    items: [{ key: 'selected', photoTargets }],
  });
  view.mockResolvedValueOnce({ readKey: 'read' });
  const { host, app, query } = mount();
  await vi.waitFor(() => expect(host.querySelector('.photo')).toBeTruthy());
  expect(view).not.toHaveBeenCalled();
  expect(ack).not.toHaveBeenCalled();
  host.querySelector<HTMLButtonElement>('.photo')?.click();
  const shown = { ...target, daily: query, readKey: 'read' };
  await vi.waitFor(() => expect(ack).toHaveBeenCalledWith(shown));
  expect(view).toHaveBeenCalledWith({ ...target, daily: query });
  app.unmount();
});

// 缺资料时只有获准申请对应事项才提供补齐入口。
it('待补入口只传名册键与资料类型', async () => {
  const fields = { 'bank.missing': 'true', 'identity.missing': 'true' };
  const item = { key: 'selected', fields, actions: ['requestCard'] };
  lookup.mockResolvedValueOnce({ snapshot: 's', items: [item] });
  const { host, app, query } = mount();
  const buttons = () =>
    [...host.querySelectorAll('button')].filter(
      (el) => el.textContent === 'personnelDetail.complete',
    );
  await vi.waitFor(() => expect(buttons()).toHaveLength(1));
  buttons()[0]?.click();
  expect(push).toHaveBeenCalledWith({
    name: 'PersonnelRoster',
    query: { key: 'selected', kind: 'card' },
  });
  // 补卡复用同一原始快照。
  expect(takeDaily('card', 'selected')).toEqual(query);
  app.unmount();
});

// 只核对权限版本，普通详情的敏感资料不随计时器反复读取。
function accessSample(version: string, masked?: Record<string, string>) {
  const item = { key: 'selected', fields: { name: '示例甲' }, masked };
  return { snapshot: 's', items: [item], accessVersion: version };
}

// 点第一个「查看」，等完整内容显示出来。
async function pressView(host: HTMLElement, item: string, value: string) {
  reveal.mockResolvedValueOnce({ item, value });
  host.querySelector<HTMLButtonElement>('button[aria-label]')?.click();
  await vi.advanceTimersByTimeAsync(0);
}

// 每次按新序列装入详情，组件销毁后恢复真实时钟。
async function withAccess(run: (host: HTMLElement) => Promise<void>) {
  vi.useFakeTimers();
  refresh.mockClear();
  lookup.mockReset().mockResolvedValueOnce(accessSample('v1', { salary: '' }));
  reveal.mockReset();
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  const { app, host } = mount();
  try {
    await vi.advanceTimersByTimeAsync(0);
    // 打开时只有遮住的样子，也没有请求完整内容。
    expect(host.textContent).toContain('••••••');
    expect(host.textContent).not.toMatch(/6,?100/);
    expect(reveal).not.toHaveBeenCalled();
    await pressView(host, 'salary', '6100.00');
    expect(host.textContent).toContain('6,100.00');
    await run(host);
  } finally {
    app.unmount();
    hidden.mockRestore();
    vi.useRealTimers();
  }
}

// 调薪入口看有没有工资这一项，不看金额。
it('工资遮住时仍能从详情调薪，没有这一项权限时不出现', async () => {
  const query = { key: 'selected', snapshot: 's', day: '2026-12-28' };
  const item = { key: query.key, actions: ['pay_change'] };
  lookup.mockReset();
  lookup.mockResolvedValueOnce({
    snapshot: 's',
    items: [{ ...item, masked: { salary: '', 'bank.number': '5678' } }],
  });
  const first = mount();
  const word = 'personnelProfile.salary';
  await vi.waitFor(() => expect(first.host.textContent).toContain(word));
  expect(first.host.textContent).toContain('•••• 5678');
  first.app.unmount();
  const masked = { 'bank.number': '5678' };
  lookup.mockResolvedValueOnce({ snapshot: 's', items: [{ ...item, masked }] });
  const next = mount();
  await vi.waitFor(() => expect(next.host.textContent).toContain('5678'));
  expect(next.host.textContent).not.toContain(word);
  next.app.unmount();
});

// 两家公司的同一位员工，工资各看各的。
function companySample(key: string) {
  const companies = { selected: '甲', other: '乙' };
  return {
    snapshot: 's',
    items: [{ key, companies, masked: { salary: '' } }],
  };
}

// 「查看」带上当前公司的定位，切换公司后上一家的内容马上消失。
it('切换公司后重新遮住，再看时用新公司的定位', async () => {
  vi.useFakeTimers();
  lookup.mockReset().mockResolvedValueOnce(companySample('selected'));
  const { app, host, query } = mount();
  try {
    await vi.advanceTimersByTimeAsync(0);
    await pressView(host, 'salary', '6100.00');
    expect(host.textContent).toContain('6,100.00');
    lookup.mockResolvedValueOnce(companySample('other'));
    host.querySelector<HTMLElement>('[data-tabs]')?.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(host.textContent).not.toContain('6,100.00');
    await pressView(host, 'salary', '7200.00');
    const target = { ...query, key: 'other' };
    expect(reveal).toHaveBeenLastCalledWith({ target, item: 'salary' });
    expect(host.textContent).toContain('7,200.00');
  } finally {
    app.unmount();
    vi.useRealTimers();
  }
});

it('详情仅查授权版本，变更时先清空再读，旧工资不闪回', async () => {
  await withAccess(async (host) => {
    lookup
      .mockResolvedValueOnce({ accessVersion: 'v1' })
      .mockResolvedValueOnce({ accessVersion: 'v2' });
    let resume = () => {};
    lookup.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resume = () => resolve(accessSample('v2', { salary: '' }));
        }),
    );
    await vi.advanceTimersByTimeAsync(5000);
    expect(lookup).toHaveBeenLastCalledWith({
      key: 'selected',
      snapshot: 's',
      accessOnly: true,
    });
    expect(host.textContent).toContain('6,100.00');
    await vi.advanceTimersByTimeAsync(5000);
    expect(host.textContent).not.toContain('示例甲');
    expect(lookup).toHaveBeenCalledTimes(4);
    expect(refresh).not.toHaveBeenCalled();
    resume();
    await vi.advanceTimersByTimeAsync(0);
    expect(host.textContent).toContain('示例甲');
    expect(host.textContent).toContain('••••••');
    expect(host.textContent).not.toContain('6,100.00');
  });
});

it('隐藏时暂停，窗口激活立即复核，失权立即清空且不重试', async () => {
  await withAccess(async (host) => {
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(11_000);
    expect(lookup).toHaveBeenCalledTimes(1);
    hidden.mockReturnValue(false);
    lookup
      .mockResolvedValueOnce({ accessVersion: 'v1' })
      .mockRejectedValueOnce({ code: 403 });
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(0);
    expect(lookup).toHaveBeenCalledTimes(2);
    window.dispatchEvent(new Event('focus'));
    await vi.advanceTimersByTimeAsync(0);
    expect(host.textContent).not.toContain('示例甲');
    await vi.advanceTimersByTimeAsync(10_000);
    expect(lookup).toHaveBeenCalledTimes(3);
    expect(refresh).toHaveBeenCalledOnce();
  });
});

// 权限改变后原快照可能同时过期，禁止用相邻行或原工资顶替。
it('权限变更重读时快照失效，清空原行并要求刷新名册', async () => {
  await withAccess(async (host) => {
    lookup
      .mockResolvedValueOnce({ accessVersion: 'v2' })
      .mockResolvedValueOnce({ reset: true });
    await vi.advanceTimersByTimeAsync(5000);
    expect(host.textContent).not.toContain('示例甲');
    expect(host.textContent).not.toContain('6,100.00');
    expect(refresh).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(5000);
    expect(lookup).toHaveBeenCalledTimes(3);
  });
});
