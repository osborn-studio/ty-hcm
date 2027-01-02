// 真实办理弹窗挂载，验证保存失败和冲突时的草稿。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import ProfilePanel from '../panel.vue';

// 重置必须在表单卸载前完成，模拟第二个表单等待挂载的行为。
let activeHost: HTMLElement;
const mountedDuringReset: boolean[] = [];
async function resetForm() {
  await nextTick();
  mountedDuringReset.push(activeHost.textContent?.includes('draft') ?? false);
}
const save = vi.hoisted(() => vi.fn()); // 保存回执
const correct = vi.hoisted(() => vi.fn()); // 证件申请
const basis = vi.hoisted(() => vi.fn()); // 范围依据
const swap = vi.hoisted(() => vi.fn()); // 换卡申请
type Typed = (values: Record<string, string>) => void;
const typed = vi.hoisted(() => [] as Typed[]); // 各表单的输入回调
const values = {
  phone: '10000000002',
  reason: '本人申请',
  kind: 'PASSPORT',
  expiry: '2031-01-01',
  value: 'TEST0002',
}; // 合成输入
// 换卡表单没有证件种类，不能混用上面的输入。
const cardValues = {
  reason: '本人申请',
  bank: '合成银行',
  number: '000012345678',
};
let filled: object = values; // 本例表单交出的输入
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/api', () => ({
  usePersonnel: () => ({
    roster: {
      ReadProfileBasis: basis,
      ChangeProfilePhone: save,
      ChangeProfileIdentity: correct,
      ReadCardBasis: basis,
      SubmitCard: swap,
    },
  }),
  personnelFailure: (error: { code: number }) => error.code,
  personnelCommand: (write: (data: object) => Promise<unknown>) => write,
}));
vi.mock('@vben/common-ui', () => ({
  useVbenModal: () => [
    { template: '<main><slot/><slot name="footer"/></main>' },
    { open: vi.fn(), close: vi.fn() },
  ],
}));
// 只替换表单容器，不替换业务动作。
vi.mock('#/adapter/form', () => ({
  useVbenForm: ({ handleValuesChange }: { handleValuesChange?: Typed }) => {
    if (handleValuesChange) typed.push(handleValuesChange);
    return [
      { template: '<div>draft</div>' },
      {
        resetForm,
        setState: vi.fn(),
        validate: async () => ({ valid: true }),
        getValues: async () => filled,
      },
    ];
  },
}));
vi.mock('../../shared', () => ({
  PersonnelState: { template: '<section><slot/></section>' },
  PersonnelCompare: { props: ['rows'], template: '<div>{{rows}}</div>' },
  PersonnelUpload: { template: '<div/>' },
  PersonnelTag: { template: '<div/>' },
}));

// 同一个人重读后应看到新内容。
const row = {
  actions: ['changePhone'],
  personId: '007',
  fields: { phone: '10000000001' },
};
const read = vi.fn(async () => ({ ...row, fields: { phone: '10000000003' } }));

// 合成的证件资料和当前经办人已归单的证明。
const person = {
  actions: ['requestIdentity'],
  personId: '009',
  fields: { 'identity.kind': 'PASSPORT' },
  masked: { 'identity.number': '0001' },
};
const readIdentity = vi.fn(async () => person);
function documentBasis(edition: string) {
  return {
    personId: '009',
    field: 'ID',
    basis: 'same',
    materials: [{ category: 'PROOF', assetId: '03', sequence: 1, edition }],
  };
}

// 合成的工资卡资料，旧卡号只有后四位。
const holder = {
  actions: ['requestCard'],
  personId: '011',
  fields: { name: '示例乙' },
  masked: { 'bank.number': '5678' },
};
const details = {
  card: { row: holder, read: vi.fn(async () => holder) },
  identity: { row: person, read: readIdentity },
  phone: { row, read },
};

// 文本内容用于验证新旧对照和操作入口。
function mount(entry: keyof typeof details = 'phone') {
  const host = document.createElement('div');
  activeHost = host;
  const app = createApp(ProfilePanel, { entry, ...details[entry] });
  app.component('a-button', { template: '<button><slot/></button>' });
  // 补全全局注册，避免组件解析警告。
  app.component('a-tabs', {
    emits: ['change'],
    template:
      '<button class="switch" @click="$emit(\'change\', \'ID\')">证件</button>',
  });
  for (const name of ['a-tab-pane', 'a-tag'])
    app.component(name, { template: '<div><slot/></div>' });
  app.mount(host);
  return { app, host };
}

// 冲突不能自动覆盖，最新值与本次输入同时保留。
it('手机号冲突先回读，与草稿并排，用户确认前不重办', async () => {
  basis
    .mockResolvedValueOnce({ personId: '007', basis: 'v1' })
    .mockResolvedValueOnce({ personId: '007', basis: 'v2' });
  save.mockRejectedValueOnce({ code: 409 });
  const { app, host } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('draft'));
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() => expect(host.textContent).toContain('10000000003'));
  expect(host.textContent).toContain(values.phone);
  expect(save).toHaveBeenCalledTimes(1);
  expect(read).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 旧快照已不可读时不能继续覆盖。
it('冲突后回读失败只能重读，不能提交旧依据', async () => {
  basis.mockResolvedValueOnce({ personId: '007', basis: 'v1' });
  read.mockRejectedValueOnce({ code: 409 });
  save.mockRejectedValueOnce({ code: 409 });
  const { app, host } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('draft'));
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.changed'),
  );
  expect(host.textContent).not.toContain('personnelProfile.continue');
  expect(host.textContent).toContain('personnel.retry');
  app.unmount();
});

// 手机保存超时只读，不能通过再次点击重复更正。
it('结果未知时只查询，显示新取到的手机和未确认提示', async () => {
  basis.mockResolvedValue({ personId: '007', basis: 'v3' });
  save.mockClear().mockRejectedValueOnce({ code: 503 });
  const { app, host } = mount();
  await vi.waitFor(() => expect(host.textContent).toContain('draft'));
  const press = () =>
    host.querySelector<HTMLButtonElement>('button:last-child')?.click();
  press();
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.check'),
  );
  press();
  await vi.waitFor(() => expect(host.textContent).toContain('10000000003'));
  expect(host.textContent).toContain('personnelProfile.unknown');
  expect(host.textContent).not.toContain('personnelProfile.save');
  expect(save).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 等待弹窗完成当前操作，再按可见的主按钮。
async function pressWhen(host: HTMLElement, key: string) {
  await vi.waitFor(() =>
    expect(host.textContent).toContain(`personnelProfile.${key}`),
  );
  host.querySelector<HTMLButtonElement>('button:last-child')?.click();
}

// 专用冲突只引导经办人去合并，不能进入通用继续确认。
it('证件重复时保留草稿、提示合并且阻止原号再次提交', async () => {
  const reason = 'PER_DOCUMENT_DUPLICATE';
  basis.mockResolvedValueOnce(documentBasis('1'));
  correct.mockRejectedValueOnce({ code: 409, reason });
  const { app, host } = mount('identity');
  await pressWhen(host, 'uploaded');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.duplicate'),
  );
  expect(host.textContent).not.toContain(reason);
  expect(host.textContent).toContain(values.value);
  expect(
    host.querySelector<HTMLButtonElement>('button:last-child')?.disabled,
  ).toBe(true);
  expect(readIdentity).not.toHaveBeenCalled();
  expect(correct).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 旧号码只有后四位，相同与否由后台判断。不能当成资料已变化，让人重新核对。
it('新号码和在用号码相同时保留草稿并说明原因，原号不能再交', async () => {
  const reason = 'PER_NUMBER_UNCHANGED';
  readIdentity.mockClear();
  basis.mockResolvedValueOnce(documentBasis('1'));
  correct.mockClear().mockRejectedValueOnce({ code: 409, reason });
  const { app, host } = mount('identity');
  await pressWhen(host, 'uploaded');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.sameNumber'),
  );
  expect(host.textContent).not.toContain('personnelProfile.changed');
  expect(host.textContent).not.toContain(reason);
  expect(host.textContent).toContain(values.value);
  const submit = host.querySelector<HTMLButtonElement>('button:last-child');
  expect(submit?.disabled).toBe(true);
  expect(readIdentity).not.toHaveBeenCalled();
  expect(correct).toHaveBeenCalledTimes(1);
  app.unmount();
});

// 卡号只差空格仍是原号，真正改过才放开提交。
it('换卡填了在用卡号时说明原因，改成新号后可以再交', async () => {
  const materials = [
    { category: 'BANK_CARD', assetId: '05', sequence: 1, edition: '1' },
  ];
  basis.mockResolvedValueOnce({ personId: '011', basis: 'c1', materials });
  swap.mockRejectedValueOnce({ code: 409, reason: 'PER_NUMBER_UNCHANGED' });
  filled = cardValues;
  const { app, host } = mount('card');
  const input = typed.at(-1);
  await pressWhen(host, 'uploaded');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelProfile.sameNumber'),
  );
  const submit = () =>
    host.querySelector<HTMLButtonElement>('button:last-child');
  input?.({ number: '0000 1234 5678' });
  await nextTick();
  expect(submit()?.disabled).toBe(true);
  input?.({ number: '000012349999' });
  await nextTick();
  expect(submit()?.disabled).toBe(false);
  expect(host.textContent).not.toContain('personnelProfile.sameNumber');
  expect(JSON.stringify(swap.mock.calls)).not.toMatch(/•/);
  filled = values;
  app.unmount();
});

// 材料可以单独替换，冲突回读即使工作依据不变也要读新版本。
it('证件更正冲突后核对最新的已归单证明版本', async () => {
  basis
    .mockResolvedValueOnce(documentBasis('8'))
    .mockResolvedValueOnce(documentBasis('9'));
  correct
    .mockClear()
    .mockRejectedValueOnce({ code: 409 })
    .mockResolvedValueOnce({ state: 'PENDING' });
  const { app, host } = mount('identity');
  await pressWhen(host, 'uploaded');
  // 旧号码只显示遮住的样子，没有「查看」。
  expect(host.textContent).toContain('•••• 0001');
  expect(host.textContent).not.toContain('personnel.view');
  await pressWhen(host, 'continue');
  await pressWhen(host, 'submit');
  await vi.waitFor(() => expect(correct).toHaveBeenCalledTimes(2));
  expect(correct.mock.calls.map(([body]) => body.proofEdition)).toEqual([
    '8',
    '9',
  ]);
  expect(JSON.stringify(correct.mock.calls)).not.toMatch(/•|0001/);
  app.unmount();
});

// 姓名和证件两项获权时，从姓名切换到证件，旧表单必须在重置完成后才离开。
it('切换证件保留挂载直至两个表单都完成清理', async () => {
  person.actions.push('requestName');
  basis
    .mockResolvedValueOnce({ ...documentBasis('1'), field: 'NAME' })
    .mockResolvedValueOnce(documentBasis('2'));
  const { app, host } = mount('identity');
  try {
    await vi.waitFor(() => expect(host.querySelector('.switch')).toBeTruthy());
    host.querySelector<HTMLButtonElement>('.switch')?.click();
    await vi.waitFor(() => expect(mountedDuringReset).toHaveLength(2));
    expect(mountedDuringReset).toEqual([true, true]);
    await vi.waitFor(() =>
      expect(basis).toHaveBeenLastCalledWith({ personId: '009', field: 'ID' }),
    );
  } finally {
    person.actions.pop();
    app.unmount();
  }
});
