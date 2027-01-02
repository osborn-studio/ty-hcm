// 到岗和改期面板的展示顺序、提醒和变化表，办理流程由同目录其他用例负责。
import type { Component } from 'vue';
import { createApp, nextTick } from 'vue';

import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import Reschedule from '../reschedule/index.vue';
import Arrival from './index.vue';

// 只回合成数据。
// 只准备这两块面板会读取的接口。
const api = vi.hoisted(() => ({
  arrival: {
    ReadPersonnelArrival: vi.fn(),
    PreviewReschedule: vi.fn(),
    ReadReschedule: vi.fn(),
  },
  verify: { ReadEntryVerification: vi.fn() },
  approval: {
    PreviewPersonnelApproval: vi.fn(),
    ChangePersonnelApproval: vi.fn(),
  },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values: object = {}) =>
    [key, ...Object.values(values)].join(' '),
}));
// 失败说明用真实实现，只替换请求。
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  usePersonnel: () => api,
  onPersonnelClear: vi.fn(),
}));
vi.mock('@vben/common-ui', () => ({
  useVbenModal: () => [
    { props: ['title'], template: '<section>{{title}}<slot/></section>' },
    { open: vi.fn(), close: vi.fn() },
  ],
}));
vi.mock('ant-design-vue', () => ({ notification: { success: vi.fn() } }));
// 表单只留一个日期输入，用来触发改动。
vi.mock('../entry-fields.vue', () => ({
  default: {
    props: ['schema', 'values'],
    emits: ['change'],
    methods: { validate: () => ({ valid: true }), flush: () => undefined },
    template:
      '<form><input data-day @input="$emit(\'change\', { day: $event.target.value })"/></form>',
  },
}));
// 状态提示用真实组件，照片只写名称。
vi.mock('#/views/app/personnel/shared', async () => {
  const { default: PersonnelState } = await import(
    '../../personnel/shared/personnel-state.vue'
  );
  // 这两块和本组用例无关，用空组件代替。
  const empty = { template: '<i/>' };
  return {
    PersonnelState,
    PersonnelPhoto: {
      props: ['label'],
      template: '<figure>{{label}}</figure>',
    },
    PersonnelReason: empty,
    PersonnelHistory: empty,
  };
});

// 已批准、可以当场查验的原行。
// 虚构的待到岗记录。
const row = {
  actions: ['ARRIVED', 'ACTUAL_DATE', 'NO_SHOW', 'CHANGE_PLAN'],
  progress: '待到岗',
  caseId: '01',
  revisionId: '02',
  revisionNo: '02',
  version: '08',
  executionVersion: '09',
  effectiveOn: '2026-12-23',
  employeeName: '虚构甲',
  storeName: '一店',
  positionName: '店员',
};
// 到岗当天可以办理的单据状态。
const detail = {
  caseId: '01',
  version: '03',
  executionState: 'READY',
  businessDay: '2026-12-23',
};
let app: ReturnType<typeof createApp>;
let root: HTMLElement;
// 每个用例先给出能正常到岗的数据。
beforeEach(() => {
  api.arrival.ReadPersonnelArrival.mockResolvedValue(detail);
  api.verify.ReadEntryVerification.mockResolvedValue({
    stage: 'ARRIVAL',
    mode: 'SELF',
    target: { caseId: '01', revisionId: '02', version: '03' },
    values: { name: '虚构甲' },
    originals: [{ category: 'ID_FRONT', assetId: '1', edition: '1' }],
  });
});
afterEach(() => {
  app.unmount();
  vi.resetAllMocks();
});

// 用真实的状态、提醒和资料组件，只替换全局按钮与复选框。
async function mount(panel: Component) {
  app = createApp(panel, { row, action: 'ARRIVED' });
  app.component('a-button', {
    props: ['type'],
    template: '<button :data-type="type"><slot/></button>',
  });
  app.component('a-checkbox', {
    emits: ['update:checked'],
    template: '<label @click="$emit(\'update:checked\', true)"><slot/></label>',
  });
  root = document.createElement('div');
  app.mount(root);
  await vi.waitFor(() => expect(root.textContent).toContain('虚构甲'));
  await nextTick();
}
// 某段文字第一次出现的位置，用来比较先后。
const at = (text: string) => root.textContent?.indexOf(text) ?? -1;
// 主按钮只能有一个。
const primary = () => root.querySelectorAll('[data-type=primary]');

// 顺序按页面文字出现的先后判断。
it('到岗先写谁、哪天、核对什么，再给已到岗', async () => {
  await mount(Arrival);
  await vi.waitFor(() =>
    expect(at('personnelArrival.matched')).toBeGreaterThan(0),
  );
  const lead = at('osEntry.arrival.leadPost 虚构甲 2026-12-23 一店 · 店员');
  expect(lead).toBeGreaterThan(0);
  expect(at('osEntry.arrival.checks')).toBeGreaterThan(lead);
  expect(at('personnelArrival.arrive')).toBeGreaterThan(
    at('personnelArrival.matched'),
  );
  expect(primary()).toHaveLength(1);
  expect(root.textContent).toContain('osEntry.arrival.tick');
});

// 没到入职日期也能先查验。能按实改期的人给勾选，其他人只说明该找谁。
it.each([
  [['ACTUAL_DATE', 'REPORT'], 'personnelArrival.early', true],
  [['MISMATCH', 'REPORT'], 'personnelArrival.earlyOther', false],
])('提前到店时 %s 看到 %s', async (actions, hint, tick) => {
  const visit = { ...detail, businessDay: '2026-12-22', actions };
  api.arrival.ReadPersonnelArrival.mockResolvedValue(visit);
  await mount(Arrival);
  await vi.waitFor(() => expect(root.querySelector('figure')).not.toBeNull());
  const notes = [...root.querySelectorAll('.check-form *')].map((node) =>
    node.textContent?.trim(),
  );
  expect(notes).toContain(hint);
  expect(root.textContent?.includes('personnelArrival.matched')).toBe(tick);
});

// 手机单列时文档顺序就是阅读顺序。
it('证件照片排在勾选核对之前，手机上先看照片再勾选', async () => {
  await mount(Arrival);
  await vi.waitFor(() => expect(root.querySelector('figure')).not.toBeNull());
  const box = [...root.querySelectorAll('label')].at(-1) as HTMLElement;
  const order = root.querySelector('figure')?.compareDocumentPosition(box) ?? 0;
  expect(order & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

// 没有权限和服务不可用要分开说。
it.each([
  [404, 'os.state.denied'],
  [503, 'personnel.failed'],
])('读取失败 %s 时写明原因并能再试，不说成结果待确认', async (code, text) => {
  api.arrival.ReadPersonnelArrival.mockRejectedValue(
    Object.assign(new Error('PER_FAILED'), { code }),
  );
  app = createApp(Arrival, { row, action: 'ARRIVED' });
  app.component('a-button', { template: '<button><slot/></button>' });
  root = document.createElement('div');
  app.mount(root);
  await vi.waitFor(() =>
    expect(root.querySelector('[role=alert]')?.textContent).toContain(text),
  );
  // 要能原地再试，不用关掉重开。
  expect(root.textContent).toContain('personnel.retry');
  expect(root.textContent).not.toContain('personnel.unknown');
});

// 新日期只在表单里改，不提交。
it('改期用变化表写清原日期和新日期，没选之前写明还没选', async () => {
  await mount(Reschedule);
  const cells = () =>
    [...root.querySelectorAll('tbody td')].map((node) => node.textContent);
  expect(cells()).toEqual(['2026-12-23', 'osEntry.arrival.unpicked']);
  expect(root.textContent).toContain('osEntry.arrival.keep');
  const input = root.querySelector('[data-day]') as HTMLInputElement;
  input.value = '2026-12-24';
  input.dispatchEvent(new Event('input'));
  await nextTick();
  expect(cells()).toEqual(['2026-12-23', '2026-12-24']);
  expect(primary()).toHaveLength(1);
});

// 实际日期被锁后，获权的人要看到锁了哪几天。只锁一天和没有止日的分开写。
it.each([
  [{ from: '2026-12-22', until: '2026-12-23' }, 'lockDay 2026-12-22'],
  [{ from: '2026-12-22' }, 'lockFrom 2026-12-22'],
  [
    { from: '2026-12-31', until: '2027-01-03' },
    'lockSpan 2026-12-31 2027-01-03',
  ],
])('受阻详情写明涉及日期 %o', async (lock, text) => {
  const locks = [{ business: 'ENTRY', ...lock }];
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...detail,
    executionState: 'BLOCKED',
    issue: 'PER_PERIOD_LOCK',
    lockBasis: JSON.stringify({ from: lock.from, locks }),
  });
  await mount(Arrival);
  await vi.waitFor(() =>
    expect(at('personnelArrival.lockedDetails')).toBeGreaterThan(-1),
  );
  expect(root.textContent).toContain(
    `personnelArrival.lockDates personnelArrival.${text}`,
  );
});

// 按钮文字对应的按钮。
const button = (name: string) =>
  [...root.querySelectorAll('button')].find(
    (node) => node.textContent?.trim() === `personnelArrival.${name}`,
  );

// 已报到并亲验过的单，勾选后点“已到岗”，受理后没有结果。
async function interrupt() {
  const visit = { ...detail, state: 'INSPECTED', actualDay: row.effectiveOn };
  api.arrival.ReadPersonnelArrival.mockResolvedValue({
    ...visit,
    facts: [{ id: '07', kind: 'REPORT', actualDay: row.effectiveOn }],
  });
  api.approval.PreviewPersonnelApproval.mockResolvedValue({ proof: '依据' });
  api.approval.ChangePersonnelApproval.mockResolvedValue({
    execution: 'CHECKING',
  });
  await mount(Arrival);
  await vi.waitFor(() => expect(button('arrive')).toBeDefined());
  root.querySelector('label')?.click();
  await nextTick();
  button('arrive')?.click();
  await vi.waitFor(() => expect(at('unknown')).toBeGreaterThan(-1));
}
// 一分钟内不让离开，过后写明单据编号和能做的事，并能关窗。
it('一直没有结果时说明下一步，并可以先关窗', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    await interrupt();
    expect(button('cancel')?.disabled).toBe(true);
    expect(at('personnelArrival.stalled')).toBe(-1);
    vi.advanceTimersByTime(60_000);
    await nextTick();
    expect(at('personnelArrival.stalled 01')).toBeGreaterThan(-1);
    expect(button('return')?.disabled).toBe(false);
    expect(button('query')).toBeDefined();
    expect(button('arrive')).toBeUndefined();
  } finally {
    vi.useRealTimers();
  }
});
