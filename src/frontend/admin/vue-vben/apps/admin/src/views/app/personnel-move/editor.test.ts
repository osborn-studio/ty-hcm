// 图42、44挂载真实办理页，核对保存、送审与失败保留输入。
import { createApp, nextTick } from 'vue';

import { notification } from 'ant-design-vue';
import { expect, it, vi } from 'vitest';

import Editor from './editor.vue';

// 使用实际命令工具，仅替换外部访问。
const calls = vi.hoisted(() => ({
  save: vi.fn(),
  list: vi.fn(),
  read: vi.fn(), // 原请求回执
  update: vi.fn(), // 修改同一稿
  reveal: vi.fn(), // 查看变动前工资
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../api/composables/personnel-command')),
  ...(await import('../../../api/composables/personnel')),
  usePersonnel: () => ({
    approval: { ReadPersonnelPageCompare: calls.read },
    roster: { DetailDaily: vi.fn(), RevealDaily: calls.reveal },
    move: {
      CreatePersonnelMove: calls.save,
      ListPersonnelMoves: calls.list,
      SavePersonnelPageRevision: calls.update,
    },
  }),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot/></main>' },
}));
vi.mock('ant-design-vue', () => ({
  Alert: { props: ['message'], template: '<p>{{message}}</p>' },
  DatePicker: { template: '<i/>' },
  notification: { success: vi.fn() },
}));
vi.mock('../personnel/shared', () => ({
  PersonnelState: { template: '<section><slot/></section>' },
  PersonnelTag: { template: '<i/>' },
  PersonnelCompare: { template: '<i/>' },
}));
vi.mock('./checks.vue', () => ({ default: { template: '<i/>' } }));
vi.mock('./action.vue', () => ({ default: { template: '<p>review</p>' } }));

// 选择器发出后台已允许的转正动作。
vi.mock('./employee.vue', () => ({
  default: {
    mounted(this: { $emit: (key: string, ...values: unknown[]) => void }) {
      this.$emit(
        'select',
        {
          employmentNo: 'e',
          employmentVersion: '1',
          actions: ['regularize'],
          actionObjects: { regularize: 'a' },
        },
        '2026-12-20',
        { query: { key: 'k', snapshot: 's' }, version: 'v1' },
      );
      this.$emit('update:kind', 'PROBATION');
      this.$emit('update:date', '2027-01-01');
    },
    template: '<span/>',
  },
}));
vi.mock('./fields.vue', () => ({
  default: {
    props: ['modelValue', 'reveal'],
    template:
      '<textarea v-model="modelValue.reason"/><b @click="reveal.read()"/>',
  },
}));

// 用实际输入事件写入原因。
function createEditor() {
  const app = createApp(Editor);
  for (const tag of [
    'a-card',
    'a-divider',
    'a-space',
    'a-popconfirm',
    'a-button',
  ])
    app.component(tag, {
      template:
        tag === 'a-button' ? '<button><slot/></button>' : '<div><slot/></div>',
    });
  return app;
}

// 挂载编辑页并触发真实输入。
async function mount() {
  const app = createEditor();
  const host = document.createElement('div');
  app.mount(host);
  await nextTick();
  const reason = host.querySelector('textarea');
  if (!reason) throw new Error('未显示原因输入框');
  reason.value = '合成转正说明';
  reason.dispatchEvent(new Event('input'));
  await nextTick();
  const click = (name: string) =>
    [...host.querySelectorAll('button')]
      .find((el) => el.textContent?.endsWith(name))
      ?.click();
  return { app, host, click };
}

// 保存后按钮必须来自新列表，不能用回执推测。
it('先存草稿可继续送审，不重复建单', async () => {
  const row = {
    caseId: '1',
    revisionNo: '1',
    revisionId: '11',
    version: '2',
    generation: '0',
    actions: ['SUBMIT'],
  };
  calls.save.mockResolvedValueOnce({ ...row, state: 'DRAFT', generation: 0 });
  calls.list.mockResolvedValue({ items: [row] });
  const { host, click, app } = await mount();
  click('.save');
  await vi.waitFor(() => expect(calls.list).toHaveBeenCalled());
  expect(host.textContent).toContain('personnelMove.SUBMIT');
  click('.SUBMIT');
  await vi.waitFor(() => expect(host.textContent).toContain('review'));
  expect(calls.save).toHaveBeenCalledOnce();
  app.unmount();
});

// 手机上提示条会盖住核对窗的标题，所以只在停留原页时提示。
it('直接提交不弹草稿提示，只保存才弹', async () => {
  const row = {
    actions: ['SUBMIT'],
    caseId: '1',
    generation: '0',
    revisionId: '11',
    revisionNo: '1',
    version: '2',
  };
  const receipt = { ...row, generation: 0, state: 'DRAFT' };
  calls.save.mockReset().mockResolvedValue(receipt);
  calls.list.mockReset().mockResolvedValue({ items: [row] });
  const told = vi.mocked(notification.success).mockClear();
  const direct = await mount();
  direct.click('.SUBMIT');
  await vi.waitFor(() => expect(direct.host.textContent).toContain('review'));
  expect(told).not.toHaveBeenCalled();
  direct.app.unmount();
  const stay = await mount();
  stay.click('.save');
  await vi.waitFor(() => expect(told).toHaveBeenCalledOnce());
  stay.app.unmount();
});

// 首次或改稿查证时都使用受理回执中的精确定位。
const saved = {
  caseId: '9007199254740999',
  revisionId: '123',
  revisionNo: '1',
  version: '7',
  state: 'DRAFT',
};

// 模拟建单结果未知，先核对输入仍在再查证。
async function queryCreation(error: unknown) {
  calls.save.mockReset().mockRejectedValueOnce(error);
  const editor = await mount();
  const { host, click } = editor;
  click('.save');
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnelMove.QUERY'),
  );
  expect(host.querySelector('textarea')?.value).toBe('合成转正说明');
  click('.QUERY');
  return editor;
}

// 网络未知不能把原稿丢掉，点击查证不再创建。
it('结果未明时原因仍在，原请求查到受理后只读最新列表', async () => {
  calls.list.mockReset().mockResolvedValue({ items: [saved] });
  calls.read.mockReset().mockResolvedValueOnce({ result: saved });
  const { host, app } = await queryCreation(new Error('network'));
  await vi.waitFor(() => expect(calls.list).toHaveBeenCalledOnce());
  expect(calls.read).toHaveBeenCalledWith({
    requestId: calls.save.mock.calls[0]?.[0].requestId,
    resultAction: 'CREATE',
    employmentNo: 'e',
  });
  expect(host.textContent).not.toContain('personnelMove.QUERY');
  expect(calls.save).toHaveBeenCalledOnce();
  app.unmount();
});

// 未查到结果时不能把任意同名名单行当作已受理。
it('空回执只允许继续查原号，不恢复保存按钮', async () => {
  calls.list.mockClear();
  calls.read.mockReset().mockResolvedValue({});
  const { host, click, app } = await queryCreation({ code: 503 });
  await vi.waitFor(() => expect(calls.read).toHaveBeenCalledOnce());
  // 等待第一次空回执处理完毕，再次查证不属于连点。
  await vi.waitFor(() =>
    expect(host.querySelector('button[loading="false"]')).toBeTruthy(),
  );
  click('.QUERY');
  await vi.waitFor(() => expect(calls.read).toHaveBeenCalledTimes(2));
  expect(calls.read.mock.calls[1]).toEqual(calls.read.mock.calls[0]);
  expect(calls.list).not.toHaveBeenCalled();
  expect(calls.save).toHaveBeenCalledOnce();
  expect(host.textContent).not.toContain('personnelMove.save');
  expect(host.querySelector('textarea')?.value).toBe('合成转正说明');
  app.unmount();
});

// 先建立草稿，再在同一表单上改原因和保存。
async function editSaved() {
  calls.save.mockReset().mockResolvedValueOnce(saved);
  calls.list.mockReset().mockResolvedValueOnce({ items: [saved] });
  const editor = await mount();
  editor.click('.save');
  await vi.waitFor(() => expect(calls.list).toHaveBeenCalledOnce());
  const reason = editor.host.querySelector('textarea');
  if (!reason) throw new Error('未显示修改原因输入框');
  reason.value = '修改后的转正原因';
  reason.dispatchEvent(new Event('input'));
  await nextTick();
  editor.click('.save');
  return editor;
}

// 原稿只查本次修改，不携带旧版本或原建单请求号。
it('修改稿按内层请求号和原修订回查，命中后不重复改稿', async () => {
  const next = { ...saved, version: '8' };
  calls.read.mockReset().mockResolvedValueOnce({ result: next });
  calls.update.mockRejectedValueOnce(new Error('network'));
  const { app, host, click } = await editSaved();
  calls.list.mockResolvedValueOnce({ items: [next] });
  await vi.waitFor(() => expect(host.textContent).toContain('.QUERY'));
  click('.QUERY');
  await vi.waitFor(() => expect(calls.list).toHaveBeenCalledTimes(2));
  // 核对的是原稿的定位，不用写入后的版本。
  const { caseId, revisionId, revisionNo } = saved;
  expect(calls.read).toHaveBeenCalledWith({
    requestId: calls.update.mock.calls[0]?.[0].move.requestId,
    resultAction: 'SAVE',
    caseId,
    revisionId,
    revisionNo,
  });
  expect(calls.update).toHaveBeenCalledOnce();
  expect(host.textContent).not.toContain('personnelMove.QUERY');
  app.unmount();
});

it('步骤随填写推进，没保存就返回要先问一句', async () => {
  const { app, host, click } = await mount();
  const step = () => host.querySelector('[aria-current=step]')?.textContent;
  expect(step()).toContain('osMoves.moveEdit.fill');
  click('personnelMove.back');
  await nextTick();
  expect(host.textContent).toContain('osMoves.leave.dirty');
  // 输入还在，没有直接丢掉。
  expect(host.querySelector('textarea')?.value).toBe('合成转正说明');
  app.unmount();
});

// 表单只拿到「查看」的办法，点了才按选人时的定位取工资这一项。
it('变动前工资按选人时的定位查看，只问这一项', async () => {
  calls.reveal.mockResolvedValueOnce({ item: 'salary', value: '6300.00' });
  const { app, host } = await mount();
  expect(calls.reveal).not.toHaveBeenCalled();
  host.querySelector('b')?.click();
  expect(calls.reveal).toHaveBeenCalledWith({
    target: { key: 'k', snapshot: 's' },
    item: 'salary',
  });
  app.unmount();
});
