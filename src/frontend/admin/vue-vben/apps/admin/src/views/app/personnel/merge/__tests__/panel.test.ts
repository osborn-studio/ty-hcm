// 图 39 挂载真实撤销窗口，不采集原证件。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import Panel from '../panel.vue';

const open = vi.hoisted(() => vi.fn()); // 合拆草稿
const inspect = vi.hoisted(() => vi.fn()); // 原归属
const lookup = vi.hoisted(() => vi.fn()); // 按原请求号只读回查
const review = vi.hoisted(() => vi.fn()); // 预览或提交

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => ({
  usePersonnel: () => ({
    approval: { PreviewPersonnelApproval: lookup },
    roster: {
      ReadPersonnelRecordIdentity: vi.fn(async () => ({
        fromReceipt: 'A',
        toReceipt: 'B',
      })),
      OpenPersonnelRecordPair: open,
      InspectPersonnelRecordPair: inspect,
      ReviewPersonnelRecordPair: review,
    },
  }),
  personnelFailure: (e: { code: number }) => e.code,
}));
vi.mock('@vben/common-ui', () => {
  const wrapper = () => [
    { template: '<main><slot/><slot name="footer"/></main>' },
    { open: vi.fn(), close: vi.fn() },
  ];
  return { useVbenModal: wrapper, useVbenDrawer: wrapper };
});
vi.mock('../../shared', () => ({
  PersonnelState: { template: '<div><slot/></div>' },
  PersonnelTag: { template: '<div/>' },
}));
vi.mock('#/adapter/form', () => ({
  useVbenForm: () => [
    { template: '<div/>' },
    {
      validate: async () => ({ valid: true }),
      getValues: async () => ({ reason: '同名误合并' }),
    },
  ],
}));

// 从详情的原稿续办，清单的姓名不替代岗位或账号类型。
const draft = {
  kind: 'SPLIT',
  caseId: '07',
  revisionId: '08',
  revisionNo: '1',
  version: '9007199254740999',
  fromNumber: 'P1',
  toNumber: 'P2',
};
// 仅挂载外层注册控件。
const tags =
  'button space select input input-search textarea tag popconfirm input-group';
// 核实控件保留真实的勾选事件。
const verifiedSwitch = {
  template: `<button class="verify" @click="$emit('update:checked', true)"></button>`,
};
// 只注入合成定位并挂载占位控件。
function mount(recordDrafts: (typeof draft)[] = []) {
  const row = {
    recordDrafts,
    personNo: 'P1',
    recordObjectId: '07',
    actions: ['SPLIT'],
    splitRevisions: { P2: '03' },
  };
  const app = createApp(Panel, { row, split: true });
  const host = document.createElement('div');
  for (const tag of tags.split(' '))
    app.component(`a-${tag}`, {
      template:
        tag === 'button' ? '<button><slot/></button>' : '<div><slot/></div>',
    });
  app.component('a-switch', verifiedSwitch);
  app.mount(host);
  return { host, app };
}

// 原合并与两份已封闭档案。
function arrangeSplit() {
  open.mockResolvedValueOnce({
    caseId: '07',
    revisionId: '08',
    version: '1',
    revisionNo: '1',
    state: 'DRAFT',
  });
  inspect.mockResolvedValueOnce({
    kind: 'SPLIT',
    basis: 'snapshot',
    fromUse: 'NEVER',
    toUse: 'SEALED',
    fromArchive: { jobs: [{ staffNumber: '0011' }] },
    toArchive: { jobs: [{ staffNumber: '0012' }] },
  });
}

// 创建草稿后仍须逐条选择，不准跳过核实直接送审。
it('撤销按原合并建草稿，空归属不送审', async () => {
  arrangeSplit();
  const { host, app } = mount();
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('0011'));
  expect(open).toHaveBeenCalledWith(
    expect.objectContaining({
      kind: 'SPLIT',
      mergeRevisionId: '03',
      reason: '同名误合并',
    }),
  );
  expect(host.textContent).toContain('0012');
  expect(review).not.toHaveBeenCalled();
  app.unmount();
});

// 通用冲突不给出未经证实的原因，也不能进入送审。
it('撤销开单冲突时提示核对合并后的新工作和管理交接', async () => {
  open.mockRejectedValueOnce({ code: 409 });
  const { host, app } = mount();
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelMerge.blocked'),
  );
  expect(host.textContent).toContain('personnelMerge.splitCheck');
  expect(host.textContent).not.toContain('personnelProfile.submit');
  expect(review).not.toHaveBeenCalled();
  app.unmount();
});

// 只有已授权的双档清单能返回工资卡冲突，原号不得输出。
it('核对时提示先统一工资卡，不显示通用冲突或技术原因', async () => {
  open.mockResolvedValueOnce({ caseId: '07', revisionId: '08' });
  const reason = 'PER_RECORD_CARD_MISMATCH';
  inspect.mockRejectedValueOnce({ code: 409, reason });
  const { host, app } = mount();
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelMerge.cards'),
  );
  expect(host.textContent).not.toContain(reason);
  expect(host.textContent).not.toContain('personnelMerge.expired');
  expect(review).not.toHaveBeenCalled();
  app.unmount();
});

const transfer = { original: 'P1', recipient: 'P2', name: '合成姓名' };
const inventory = {
  ...draft,
  basis: 'snapshot',
  fromUse: 'SEALED',
  toUse: 'NEVER',
  fromArchive: { jobs: [{ staffNumber: '0011' }] },
  toArchive: { jobs: [{ staffNumber: '0012' }] },
  items: [
    { ...transfer, category: 'BINDING', reference: 'old' },
    {
      ...transfer,
      category: 'SEGMENT',
      reference: 'part',
      staffNumber: '0012',
      validFrom: '2025-03-01',
      validUntil: '2025-05-01',
    },
  ],
};

it('续办详情原稿直接读原清单，区分同名账号和岗位及实际末日', async () => {
  open.mockClear();
  inspect.mockClear().mockResolvedValueOnce(inventory);
  const { host, app } = mount([draft]);
  host.querySelector<HTMLButtonElement>('button')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('2025-04-30'));
  expect(inspect).toHaveBeenCalledWith({ caseId: '07', revisionId: '08' });
  expect(open).not.toHaveBeenCalled();
  const rows = [...host.querySelectorAll('tbody tr')];
  expect(rows.at(-2)?.textContent).toContain('personnelMerge.account');
  expect(rows.at(-1)?.textContent).toContain('personnelMerge.job');
  expect(rows.at(-1)?.textContent).toContain('合成姓名');
  app.unmount();
});

// 开草稿还没有审批单号，不能查询其他单据或重复开单。
it('草稿结果未知时只提示返回详情核对原稿', async () => {
  open.mockClear().mockRejectedValueOnce({ code: 503 });
  const { host, app } = mount();
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelMerge.draftUnknown'),
  );
  expect(host.textContent).not.toContain('personnelProfile.check');
  expect(host.textContent).not.toContain('personnelMerge.open');
  expect(open).toHaveBeenCalledTimes(1);
  expect(lookup).not.toHaveBeenCalled();
  app.unmount();
});

// 模拟送审已发出而回执中断，再分别返回错误动作、其他单号和原回执。
function arrangeLookup() {
  inspect.mockResolvedValueOnce({
    ...inventory,
    items: [],
    fromUse: 'AVAILABLE',
    toUse: 'AVAILABLE',
  });
  review
    .mockClear()
    .mockResolvedValueOnce({ proof: 'fresh' })
    .mockRejectedValueOnce({ code: 503 });
  const result = { caseId: '07', state: 'PENDING', resultAction: 'SUBMIT' };
  lookup
    .mockResolvedValueOnce({ ...result, resultAction: 'APPROVE' })
    .mockResolvedValueOnce({ ...result, caseId: '08' })
    .mockResolvedValueOnce(result);
}

// 在两侧选择原档并核实本人。
function verifyBoth(host: HTMLElement) {
  const inputs = host.querySelectorAll<HTMLInputElement>('tbody input');
  expect(inputs).toHaveLength(4);
  for (const input of [inputs[0], inputs[3]]) {
    if (!input) throw new Error('未找到原档选项');
    input.checked = true;
    input.dispatchEvent(new Event('change', { bubbles: true }));
  }
  for (const control of host.querySelectorAll<HTMLButtonElement>('.verify'))
    control.click();
}

// 提交时等待核实完成，回查时无需再次核实。
async function loseReceipt() {
  arrangeLookup();
  const { host, app } = mount([draft]);
  host.querySelector<HTMLButtonElement>('button')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('0011'));
  verifyBoth(host);
  const press = () =>
    host.querySelector<HTMLButtonElement>('main > button:last-child')?.click();
  await vi.waitFor(() =>
    expect(host.querySelector('main > button:last-child:disabled')).toBeNull(),
  );
  press();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.check'),
  );
  return { app, host, press };
}

// 等待回查完成和按钮解锁后再查询下一次。
async function unmatched(host: HTMLElement, press: () => void) {
  for (const count of [1, 2]) {
    press();
    await nextTick();
    await vi.waitFor(() =>
      expect(host.querySelector('main > button:disabled')).toBeNull(),
    );
    await vi.waitFor(() => expect(lookup).toHaveBeenCalledTimes(count));
    expect(host.textContent).toContain('personnelProfile.check');
  }
}

// 未核准原单和原动作前，不能把同单其他审批动作当作本次提交。
it('撤销送审超时仅用原号回查，动作不匹配时继续等待', async () => {
  const { app, host, press } = await loseReceipt();
  const requestId = review.mock.calls[1]?.[0].action.requestId;
  expect(requestId).toBeTruthy();
  await unmatched(host, press);
  press();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelMerge.submitted'),
  );
  const query = { caseId: '07', action: 'SUBMIT', requestId, resultOnly: true };
  expect(lookup.mock.calls).toStrictEqual([[query], [query], [query]]);
  expect(review).toHaveBeenCalledTimes(2);
  app.unmount();
});

// 两边各用哪张必须在送审前看到，送审后继续提示核对。
it('换过工资卡再拆开时，先说明两边各用哪张，送审后提醒核对', async () => {
  const card = { category: 'CARD', reference: 'NEW', recipient: 'P1' };
  const items = [card, { ...card, reference: 'ORIGINAL', recipient: 'P2' }];
  const use = { fromUse: 'AVAILABLE', toUse: 'AVAILABLE' };
  inspect.mockResolvedValueOnce({ ...inventory, ...use, items });
  review
    .mockClear()
    .mockResolvedValueOnce({ proof: 'fresh' })
    .mockResolvedValueOnce({ state: 'PENDING' });
  const { host, app } = mount([draft]);
  host.querySelector<HTMLButtonElement>('button')?.click();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('0011 personnelMerge.cardNEW'),
  );
  expect(host.textContent).toContain('0012 personnelMerge.cardORIGINAL');
  expect(host.textContent).not.toContain('personnelMerge.cardHint');
  verifyBoth(host);
  await vi.waitFor(() =>
    expect(host.querySelector('main > button:last-child:disabled')).toBeNull(),
  );
  host.querySelector<HTMLButtonElement>('main > button:last-child')?.click();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelMerge.submitted'),
  );
  expect(host.textContent).toContain('personnelMerge.cardCheck');
  app.unmount();
});
