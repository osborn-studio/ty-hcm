// 图 12 通过实际弹窗测试预览、二次确认、网络失联和同号核对。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import EntryAction from './entry-action.vue';

const methods = vi.hoisted(() => ({
  candidates: vi.fn(),
  preview: vi.fn(),
  commit: vi.fn(),
  message: vi.fn(),
  modal: vi.fn(),
  reason: vi.fn(),
}));
vi.mock('ant-design-vue', () => ({
  notification: { success: methods.message, error: methods.message },
}));
vi.mock('./presentation', () => ({ label: (key: string) => key }));
vi.mock('./issue-schema', () => ({ proxyFields: () => [] }));
vi.mock('./entry-fields.vue', () => ({
  default: {
    props: ['schema'],
    template:
      '<div>{{ schema[0].componentProps.options }}<i class="pick" @click="$emit(\'change\', { member: 19 })" /></div>',
  },
}));
// 捕获原页面交给共用弹窗的回调。
vi.mock('@vben/common-ui', () => ({
  useVbenModal: (options: object) => {
    methods.modal(options);
    return [
      {
        props: ['confirmDisabled'],
        template:
          '<div><slot /><button class="ok" :disabled="confirmDisabled" /></div>',
      },
      { open: vi.fn(), close: vi.fn() },
    ];
  },
}));
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelReason: {
    props: ['save', 'title', 'consequence'],
    template: '<div>{{title}} {{consequence}}</div>',
    mounted(this: { save: unknown }) {
      methods.reason(this.save);
    },
    methods: {
      open() {
        return true;
      },
      close() {
        return true;
      },
    },
  },
}));
// 业务方法由实际弹窗选择，读回使用同一请求号。
const mocks = vi.hoisted(() => ({
  usePersonnel: () => ({
    entry: {},
    verify: {},
    approval: {
      ListReassignmentCandidates: methods.candidates,
      PreviewPersonnelApproval: methods.preview,
      ChangePersonnelApproval: methods.commit,
    },
  }),
  personnelPaging: (paging: object) => paging,
  personnelCommand:
    (send: (request: object) => Promise<unknown>) => (request: object) =>
      send({ ...request, requestId: '同号' }),
  personnelFailure: (error: { code: number }) => error.code,
  personnelMessage: () => '失败',
}));
vi.mock('#/api', () => mocks);

// 使用仅有行版本的授权单据，不传证件等资料。
function mount(action = 'CANCEL') {
  const row = { caseId: '90071992547409999', revisionNo: '1', version: '8' };
  const done = vi.fn();
  const app = createApp(EntryAction, { action, row, onDone: done });
  const host = document.createElement('div');
  app.mount(host);
  const save = methods.reason.mock.calls[0]?.[0] as (
    reason: string,
  ) => Promise<void>;
  return { app, host, done, save };
}

// 切换到只核对弹窗，不再预览或编辑原因。
it('取消先说明不可恢复，回执不明后核对相同的签署内容', async () => {
  methods.preview.mockResolvedValue({ proof: '签署' });
  methods.commit
    .mockRejectedValueOnce({ code: 503 })
    .mockResolvedValue({ state: 'CANCELLED' });
  const page = mount();
  expect(page.host.textContent).toContain('cancelHint');
  expect(methods.commit).not.toHaveBeenCalled();
  await page.save('岗位关闭');
  await nextTick();
  expect(page.done).not.toHaveBeenCalled();
  expect(page.host.textContent).toContain('checkResult');
  await methods.modal.mock.calls[0]?.[0].onConfirm();
  expect(methods.preview).toHaveBeenCalledTimes(1);
  expect(methods.commit.mock.calls[1]).toEqual(methods.commit.mock.calls[0]);
  expect(page.done).toHaveBeenCalledOnce();
  page.app.unmount();
});

// 接手不使用本地成员表，候选从本单原版分页读取。
it('接手候选使用本单版本和代次，续页沿用快照', async () => {
  methods.candidates
    .mockResolvedValueOnce({
      items: [{ name: '顾甲', memberId: 19, storeName: '北店' }],
      total: '101',
      snapshot: '快照',
    })
    .mockResolvedValueOnce({
      items: [{ name: '顾乙', memberId: 20 }],
      total: '101',
    });
  const page = mount('TAKE_OVER');
  await vi.waitFor(() => expect(page.host.textContent).toContain('北店'));
  expect(methods.candidates).toHaveBeenCalledWith({
    action: 'TAKEOVER',
    caseId: '90071992547409999',
    revisionNo: '1',
    expectedVersion: '8',
    generation: 0,
    page: 1,
    pageSize: 100,
  });
  page.host.querySelector('button')?.click();
  await vi.waitFor(() => expect(page.host.textContent).toContain('顾乙'));
  expect(methods.candidates).toHaveBeenLastCalledWith(
    expect.objectContaining({ page: 2, snapshot: '快照' }),
  );
  expect(page.host.textContent).toContain('顾甲');
  page.app.unmount();
});

// 主按钮在选中可辨认的接手人后才能点，只填原因不算。
it('没选接手人时不能点接手，选中后才能点', async () => {
  methods.candidates.mockResolvedValueOnce({
    items: [{ name: '顾甲', memberId: 19, storeName: '北店' }],
  });
  const page = mount('TAKE_OVER');
  const ok = () => page.host.querySelector<HTMLButtonElement>('.ok');
  await vi.waitFor(() => expect(page.host.textContent).toContain('北店'));
  expect(ok()?.disabled).toBe(true);
  page.host.querySelector('.pick')?.dispatchEvent(new Event('click'));
  await nextTick();
  expect(ok()?.disabled).toBe(false);
  page.app.unmount();
});

// 候选过时后主按钮变成关闭，必须仍能点。
it('候选过时后仍能点关闭', async () => {
  methods.candidates.mockRejectedValueOnce({ code: 409 });
  const page = mount('TAKE_OVER');
  await vi.waitFor(() => expect(page.host.textContent).toContain('conflict'));
  expect(page.host.querySelector<HTMLButtonElement>('.ok')?.disabled).toBe(
    false,
  );
  page.app.unmount();
});

// 空候选或原版过时均不开放接手。
it.each([false, true])('候选为空或版本过期时停留提示 %s', async (stale) => {
  if (stale) methods.candidates.mockRejectedValueOnce({ code: 409 });
  else methods.candidates.mockResolvedValueOnce({ items: [] });
  const page = mount('TAKE_OVER');
  await vi.waitFor(() =>
    expect(page.host.textContent).toContain(
      stale ? 'conflict' : 'noCandidates',
    ),
  );
  expect(page.host.textContent).not.toContain('顾甲');
  page.app.unmount();
});

// 后端只给了相同姓名和门店时，不能按序号猜选接手人。
it('重名且同门店的候选不能盲选，其他门店同名仍可辨识', async () => {
  const { takeover } = await import('./takeover');
  const list = vi.fn().mockResolvedValue({
    items: [
      { memberId: 10, name: '合成甲', storeName: '一店' },
      { memberId: 11, name: '合成甲', storeName: '一店' },
      { memberId: 12, name: '合成甲', storeName: '二店' },
    ],
  });
  const page = takeover({ caseId: '001' }, list);
  await page.next();
  expect(page.data.items.map((x) => !!x.disabled)).toEqual([true, true, false]);
});

// 第二页同名时，第一页已选中的旧值同样需要重新辨认。
it('续页同名同店重验已经选中的接手人', async () => {
  const { takeover } = await import('./takeover');
  const person = { name: '合成经办人', storeName: '合成店' };
  const list = vi
    .fn()
    .mockResolvedValueOnce({
      snapshot: '快照',
      total: '101',
      items: [{ ...person, memberId: 15 }],
    })
    .mockResolvedValue({ items: [{ ...person, memberId: 18 }] });
  const page = takeover({ caseId: '01' }, list);
  await page.next();
  expect(page.selectable(15)).toBe(true);
  await page.next();
  expect(page.selectable(15)).toBe(false);
  expect(page.selectable(18)).toBe(false);
  expect(page.selectable(23)).toBe(false);
});

// 弹窗里先写清是谁的哪张单，按钮文字对应这次动作。
it.each([
  ['TAKE_OVER', 'TAKE_OVER'],
  ['WITHDRAW', 'WITHDRAW'],
  ['DELETE', 'ok'],
])('%s 写明办的是谁，确认按钮为 %s', async (action, text) => {
  methods.candidates.mockResolvedValue({ items: [] });
  const host = document.createElement('div');
  const app = createApp(EntryAction, {
    action,
    row: {
      caseId: '01',
      revisionNo: '1',
      version: '1',
      employeeName: '合成新同事',
      storeName: '合成一店',
      positionName: '合成店员',
      effectiveOn: '2026-12-08',
    },
  });
  app.mount(host);
  await nextTick();
  expect(host.querySelector('.entry-action-who')?.textContent).toBe(
    '合成新同事 · 合成一店 · 合成店员 · 2026-12-08',
  );
  expect(host.firstElementChild?.getAttribute('confirm-text')).toBe(text);
  app.unmount();
});

// 分不清的接手人立即读出，页面里不写颜色名。
it('重名候选的提醒立即读出，提示用图形加文字', async () => {
  const same = { name: '合成甲', storeName: '一店' };
  methods.candidates.mockResolvedValueOnce({
    items: [
      { ...same, memberId: 10 },
      { ...same, memberId: 11 },
    ],
    total: '101',
  });
  const page = mount('TAKE_OVER');
  await vi.waitFor(() =>
    expect(page.host.querySelector('[role=alert]')?.textContent).toContain(
      'sameCandidate',
    ),
  );
  expect(page.host.querySelector('[role=alert] svg')).not.toBeNull();
  expect(page.host.innerHTML).not.toContain('text-primary');
  page.app.unmount();
});
