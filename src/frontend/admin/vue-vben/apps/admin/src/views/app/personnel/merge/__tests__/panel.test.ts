// 图 39 挂载真实撤销窗口，不采集原证件。
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import Panel from '../panel.vue';

const open = vi.hoisted(() => vi.fn()); // 合拆草稿
const inspect = vi.hoisted(() => vi.fn()); // 原归属
const review = vi.hoisted(() => vi.fn()); // 预览或提交

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => ({
  usePersonnel: () => ({
    roster: {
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

// 只注入合成定位并挂载占位控件。
function mount() {
  const row = {
    personNo: 'P1',
    recordObjectId: '07',
    actions: ['SPLIT'],
    splitRevisions: { P2: '03' },
  };
  const app = createApp(Panel, { row, split: true });
  const host = document.createElement('div');
  // 仅挂载外层注册控件。
  const tags =
    'button space select input input-search textarea tag switch popconfirm input-group';
  for (const tag of tags.split(' '))
    app.component(`a-${tag}`, {
      template:
        tag === 'button' ? '<button><slot/></button>' : '<div><slot/></div>',
    });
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
