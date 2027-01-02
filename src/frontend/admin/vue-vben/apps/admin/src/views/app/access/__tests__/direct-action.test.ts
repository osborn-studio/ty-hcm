// 个人直授只用本次目录的业务名核对动作，内部键仅定位申请。
import type {
  AccessPanel,
  TemplateItem,
} from '#/api/composables/enterprise-access';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { afterEach, expect, it, vi } from 'vitest';

import { directChange, initialGrant } from '../direct';
import DirectEditor from '../direct-editor.vue';

// 仅替换网络与语言入口，挂载真实直授编辑器和选择器。
const api = vi.hoisted(() => ({
  PreviewDirect: vi.fn(),
  ApplyDirect: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({
    t: (key: string) => (key === 'hcm.personal.pending' ? '资料待核对' : key),
  }),
}));

// 两个动作允许复用同一对象和事项名，稳定键、原子动作仍各自唯一。
const read = {
  id: 'schedule.view',
  name: '门店排班',
  resource: 'schedule',
  action: 'view',
  objects: [{ id: 'river', name: '滨江店', kind: 'STORE', group: '甲工资组' }],
} as TemplateItem;
const download = { ...read, action: 'download', id: 'schedule.download' };
const distinct = { ...download, name: '下载门店排班 2' };

// 只变化当前获准目录，保留账号、版本与账套。
function panel(...items: TemplateItem[]) {
  return {
    userId: 12,
    bookId: '6',
    guardVersion: '77',
    revision: 'r1',
    timeZone: 'Asia/Shanghai',
    catalog: { bookId: '6', items, sourceVersion: 'v1' },
  } as AccessPanel;
}

// 其他申请字段均合法，排除日期、事由导致的误阻断。
const draft = {
  ...initialGrant(),
  itemId: 'schedule.view',
  objectId: 'river',
  until: '2099-12-01T18:00',
  dateFrom: '2099-12-01',
  dateTo: '2099-12-01',
  reason: '临时排班',
};

it.each(['GRANT', 'DENY'])('回填 %s 不得按内部键猜选同名事项', (action) => {
  for (const itemId of [draft.itemId, download.id]) {
    const input = { ...draft, action, itemId };
    expect(directChange(panel(read, download), input)).toBeUndefined();
    expect(directChange(panel(read, distinct), input)).toMatchObject({
      action,
      itemId,
      objectId: 'river',
    });
  }
});

it('同名核对按页面折叠空白，仅拦截受影响的候选', () => {
  const current = panel(
    { ...read, name: '门店 排班' },
    { ...download, name: ' 门店   排班 ' },
    { ...distinct, id: 'shift.edit', action: 'edit' },
  );
  expect(directChange(current, draft)).toBeUndefined();
  expect(
    directChange(current, { ...draft, itemId: 'shift.edit' }),
  ).toMatchObject({ itemId: 'shift.edit' });
});

// 一次仅保留一个编辑器，不改全局目录。
function editor(current: AccessPanel) {
  return mount(DirectEditor, { props: { panel: current, writable: true } });
}
let view: ReturnType<typeof editor>;
afterEach(() => {
  view?.unmount();
  vi.resetAllMocks();
});

// 只按公开控件模拟选择和回填，禁选事件也不能绕过命令校验。
function field(id: string) {
  return view.get(`[data-testid=direct-${id}]`);
}
async function select(id: string, key: string) {
  field(id).getComponent(Select).vm.$emit('update:value', key);
  await flushPromises();
}

// 与预览响应使用同一上海时刻。
async function fill(action: string) {
  await select('action', action);
  await select('item', draft.itemId);
  await select('object', draft.objectId);
  await field('until').setValue(draft.until);
  await field('date-from').setValue(draft.dateFrom);
  await field('date-to').setValue(draft.dateTo);
  await field('reason').setValue(draft.reason);
}

// 模拟自洽的回包，单靠确认的申请类型无法区分目录的两种动作。
function response(action: string) {
  return {
    action,
    effect: action === 'DENY' ? 'DENY' : 'ALLOW',
    itemName: read.name,
    objectName: '滨江店',
    until: '2099-12-01T10:00:00Z',
  };
}

it('仅同名事项禁选并标注待核对，其他合法业务名保持可选', () => {
  view = editor(
    panel(read, download, { ...distinct, id: 'shift.edit', action: 'edit' }),
  );
  const options = field('item').getComponent(Select).props('options');
  expect(options).toMatchObject([
    {
      value: read.id,
      disabled: true,
      label: expect.stringContaining('资料待核对'),
    },
    {
      value: download.id,
      disabled: true,
      label: expect.stringContaining('资料待核对'),
    },
    { value: 'shift.edit', disabled: false, label: distinct.name },
  ]);
  expect(options?.map((option) => option.label).join(' ')).not.toMatch(
    /schedule|view|download|STORE|shift/u,
  );
});

it.each(['GRANT', 'DENY'])('绕过禁选回填 %s 不应请求预览', async (action) => {
  view = editor(panel(read, download));
  api.PreviewDirect.mockResolvedValue(response(action));
  await fill(action);
  await field('preview').trigger('click');
  await flushPromises();
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  expect(api.ApplyDirect).not.toHaveBeenCalled();
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  expect(view.text()).toContain('资料待核对');
  expect(view.text()).not.toMatch(/schedule|download|river|STORE/u);
});

// 从可核对的申请出发，在确认前仅替换获准候选。
async function preview(action: string) {
  view = editor(panel(read, distinct));
  api.PreviewDirect.mockResolvedValue(response(action));
  await fill(action);
  await field('preview').trigger('click');
  await flushPromises();
  expect(field('impact').text()).toContain('甲工资组');
  expect(field('confirm').element).toBeTruthy();
  return view;
}

// 原预览不可确认且可返回，原输入仍在，不能将内部键显示成名称。
async function blocked() {
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  expect(view.find('[data-testid=direct-impact]').exists()).toBe(false);
  expect(field('issue').element).toBeTruthy();
  await field('back').trigger('click');
  expect((field('reason').element as HTMLTextAreaElement).value).toBe(
    draft.reason,
  );
  expect(view.text()).not.toMatch(/schedule|download|river|STORE/u);
  expect(api.ApplyDirect).not.toHaveBeenCalled();
}

it.each(['GRANT', 'DENY'])(
  '预览后新增同名动作使 %s 失效，恢复目录也须重新预览',
  async (action) => {
    const target = await preview(action);
    const old = field('confirm');
    await target.setProps({ panel: panel(read, download) });
    // 即使保留旧按钮引用也不能提交。
    await old.trigger('click');
    expect(api.ApplyDirect).not.toHaveBeenCalled();
    await target.setProps({ panel: panel(read, distinct) });
    await blocked();
    await field('preview').trigger('click');
    await flushPromises();
    await field('confirm').trigger('click');
    expect(api.ApplyDirect).toHaveBeenCalledOnce();
    expect(api.ApplyDirect).toHaveBeenCalledWith(
      api.PreviewDirect.mock.calls[1]?.[0],
    );
  },
);

it.each([
  panel({ ...read, action: 'download' }),
  panel({ ...read, name: '另一事项' }),
  panel({
    ...read,
    objects: read.objects?.map((row) => ({ ...row, group: '乙工资组' })),
  }),
  panel(distinct),
])('预览后所选动作、名称、组或可选性变化必须返回修改 %#', async (current) => {
  const target = await preview('GRANT');
  await target.setProps({ panel: current });
  await blocked();
});

it('请求在途时同键换动作，回包名称仍自洽也不可确认', async () => {
  view = editor(panel(read));
  await fill('GRANT');
  let accept!: (value: ReturnType<typeof response>) => void;
  api.PreviewDirect.mockReturnValueOnce(
    new Promise((resolve) => {
      accept = resolve;
    }),
  );
  await field('preview').trigger('click');
  await view.setProps({ panel: panel({ ...read, action: 'download' }) });
  accept(response('GRANT'));
  await flushPromises();
  await blocked();
});

// 新增无关候选不能阻断原申请，合法业务名仍凭原键写入。
it.each(['GRANT', 'DENY'])('可辨的 %s 确认只用预览原键', async (action) => {
  const target = await preview(action);
  await target.setProps({
    panel: panel(distinct, read, { ...distinct, id: 'third', action: 'edit' }),
  });
  await field('confirm').trigger('click');
  expect(api.ApplyDirect).toHaveBeenCalledOnce();
  const command = api.PreviewDirect.mock.calls[0]?.[0];
  expect(command).toMatchObject({ action, itemId: read.id, objectId: 'river' });
  expect(api.ApplyDirect).toHaveBeenCalledWith(command);
});

it('结果未知时目录重名也不得改号重写或丢失原单', async () => {
  api.ApplyDirect.mockRejectedValueOnce({ code: 503 });
  const target = await preview('DENY');
  await field('confirm').trigger('click');
  await flushPromises();
  await target.setProps({ panel: panel(read, download) });
  expect(target.find('[data-testid=direct-back]').exists()).toBe(false);
  await field('confirm').trigger('click');
  expect(api.ApplyDirect).toHaveBeenCalledTimes(2);
  expect(api.ApplyDirect).toHaveBeenNthCalledWith(
    2,
    api.PreviewDirect.mock.calls[0]?.[0],
  );
});

// 撤销核对原单和版本，不从新增目录重新猜选受理记录。
it('新增候选同名不改变原单撤销凭据', async () => {
  const current = panel(read, download);
  const original = {
    itemId: read.id,
    itemName: read.name,
    objectId: draft.objectId,
    objectName: '滨江店',
    effect: 'ALLOW',
    until: response('GRANT').until,
    from: '2099-11-01T00:00:00Z',
    dateFrom: draft.dateFrom,
    dateTo: draft.dateTo,
    reason: draft.reason,
    revokeReason: undefined,
    revokedAt: undefined,
    id: 'receipt',
    version: 'v7',
    status: 'ACTIVE',
  };
  current.direct = [original];
  view = editor(current);
  api.PreviewDirect.mockResolvedValue(response('REVOKE'));
  await field('revoke').trigger('click');
  await field('reason').setValue('结束代班');
  await field('preview').trigger('click');
  await flushPromises();
  // 撤销不附带任何新事项与对象。
  const request = api.PreviewDirect.mock.calls[0]?.[0];
  expect(request).toMatchObject({
    action: 'REVOKE',
    recordId: original.id,
    recordVersion: original.version,
  });
  expect(request.itemId).toBeUndefined();
  expect(request.objectId).toBeUndefined();
  await field('confirm').trigger('click');
  expect(api.ApplyDirect).toHaveBeenCalledWith(request);
});
