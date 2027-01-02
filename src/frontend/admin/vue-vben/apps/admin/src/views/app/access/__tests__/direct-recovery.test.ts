// 从权限抽屉操作真实直授表单，仅替换传送容器、语言入口和网络。
import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { bookEpoch } from '#/stores/book-epoch';

import AccessDrawer from '../access-drawer.vue';
import { messages } from '../messages';

// 预览与确认分别计数，未授权的操作不能隐式发起。
const api = vi.hoisted(() => ({
  ReadAccess: vi.fn(),
  PreviewDirect: vi.fn(),
  ApplyDirect: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({
    t: (key: keyof (typeof messages)['zh-CN']) => messages['zh-CN'][key] ?? key,
  }),
}));

// 仅使用一个获准事项和一个对象，排除候选歧义。
const item = {
  id: 'shift',
  name: '排班查看',
  objects: [{ id: 'A', name: '甲店' }],
};
const panel = {
  userId: 12,
  bookId: '6',
  guardVersion: '77',
  revision: 'r1',
  timeZone: 'Asia/Shanghai',
  catalog: { bookId: '6', items: [item] },
};
// 上海当地 10 时至 18 时，与 UTC 回包指向同一时刻。
const impact = {
  action: 'GRANT',
  effect: 'ALLOW',
  itemName: item.name,
  objectName: '甲店',
  from: '2099-12-01T02:00:00Z',
  until: '2099-12-01T10:00:00Z',
};
const earlier = { until: '2099-12-01T08:00:00Z' };

// 保留真实选账代次与账号检查。
function openDrawer() {
  return mount(AccessDrawer, {
    props: {
      actor: 8,
      row: { id: 12, status: 'NORMAL', realname: '合成店长' },
    },
    global: { stubs: { ADrawer: { template: '<div><slot /></div>' } } },
  });
}
let view: ReturnType<typeof openDrawer>;

// 仅按当前抽屉控件触发，不访问编辑器内部状态。
function field(id: string) {
  return view.get(`[data-testid=direct-${id}]`);
}

// 按目录稳定键填入完整申请。
async function fillDraft() {
  for (const [id, value] of [
    ['item', 'shift'],
    ['object', 'A'],
  ] as const) {
    field(id).getComponent(Select).vm.$emit('update:value', value);
    await view.vm.$nextTick();
  }
  // 输入按当前账套解释，保留事由前后空格。
  await field('from').setValue('2099-12-01T10:00');
  await field('until').setValue('2099-12-01T18:00');
  await field('date-from').setValue('2099-12-01');
  await field('date-to').setValue('2099-12-01');
  await field('reason').setValue(' 临时排班 ');
}

beforeEach(async () => {
  vi.resetAllMocks();
  bookEpoch.login();
  bookEpoch.begin();
  bookEpoch.finish('6');
  api.ReadAccess.mockResolvedValue(panel);
  api.PreviewDirect.mockResolvedValue(impact);
  view = openDrawer();
  await flushPromises();
  await fillDraft();
});
afterEach(() => {
  view.unmount();
  bookEpoch.logout();
  vi.restoreAllMocks();
});

// 未确认时按钮不得触发写入。
async function preview() {
  await field('preview').trigger('click');
  await flushPromises();
  expect(api.ApplyDirect).not.toHaveBeenCalled();
}

// 两个截止方向和非时间冲突都只能返回，不能采纳回包。
it.each([earlier, { until: '2099-12-01T11:00:00Z' }, { effect: 'DENY' }])(
  '直授不一致时阻断且可保留原草稿返回 %#',
  async (change) => {
    api.PreviewDirect.mockResolvedValueOnce({ ...impact, ...change });
    await preview();
    expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
    expect(view.find('[data-testid=direct-impact]').exists()).toBe(false);
    // 只有再次预览通过后才显示确认。
    expect(field('back').text()).toBe('返回修改');
    await field('back').trigger('click');
    // 未采纳任何回包时间或修改动作，未重读清掉原输入。
    expect((field('until').element as HTMLInputElement).value).toBe(
      '2099-12-01T18:00',
    );
    expect((field('reason').element as HTMLTextAreaElement).value).toBe(
      ' 临时排班 ',
    );
    expect(view.find('[data-testid=direct-issue]').exists()).toBe(false);
    expect(api.ReadAccess).toHaveBeenCalledOnce();
    expect(api.ApplyDirect).not.toHaveBeenCalled();
  },
);

// 影响不一致只能引导就地核对，刷新会销毁输入。
it('阻断提示引导返回修改和重新预览', async () => {
  api.PreviewDirect.mockResolvedValueOnce({ ...impact, ...earlier });
  await preview();
  expect(field('issue').text()).toContain('返回修改');
  expect(field('issue').text()).toContain('重新预览');
  expect(field('issue').text()).not.toContain('刷新');
});

// 只改截止，不得从响应借用新的申请字段。
function checkNewRequest() {
  const first = api.PreviewDirect.mock.calls[0]?.[0];
  // 首份申请未被回包覆盖，第二次重新生成请求号且只改截止。
  expect(api.PreviewDirect).toHaveBeenCalledTimes(2);
  const second = api.PreviewDirect.mock.calls[1]?.[0];
  expect(first.until).toBe('2099-12-01T10:00:00.000Z');
  expect(second.requestKey).not.toBe(first.requestKey);
  expect(second).toEqual({
    ...first,
    until: '2099-12-01T07:00:00.000Z',
    requestKey: expect.any(String),
  });
  return second;
}

// 经办人自行编辑后另取预览，只有第二次核对一致才能提交其原文。
it('修改申请后重新预览，使用新请求号和原稳定键', async () => {
  api.PreviewDirect.mockResolvedValueOnce({ ...impact, ...earlier });
  await preview();
  await field('back').trigger('click');
  await field('until').setValue('2099-12-01T15:00');
  api.PreviewDirect.mockResolvedValueOnce({
    ...impact,
    until: '2099-12-01T15:00:00+08:00',
  });
  await preview();
  const second = checkNewRequest();
  await field('confirm').trigger('click');
  expect(api.ApplyDirect).toHaveBeenCalledOnce();
  expect(api.ApplyDirect).toHaveBeenCalledWith(second);
});

// 慢回包不能将有效期重置为收到响应后的十分钟。
it('请求满十分钟才返回的相符预览禁止写入', async () => {
  const start = Date.now();
  const clock = vi.spyOn(Date, 'now').mockReturnValue(start);
  api.PreviewDirect.mockImplementationOnce(async () => {
    clock.mockReturnValue(start + 600_000);
    return impact;
  });
  await preview();
  // 到期响应即便仍显示按钮，点击也不能发起写入。
  if (view.find('[data-testid=direct-confirm]').exists())
    await field('confirm').trigger('click');
  expect(field('issue').text()).toContain('已变化');
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  expect(field('preview').attributes('disabled')).toBeDefined();
  expect(api.ApplyDirect).not.toHaveBeenCalled();
});

// 新账号不得看到旧请求的可操作影响或返回入口。
it('更换目标后旧预览迟到不恢复草稿', async () => {
  // 对方响应晚于当前抽屉的账号切换。
  let finish!: () => void;
  api.PreviewDirect.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = () => resolve(impact);
      }),
  );
  await preview();
  api.ReadAccess.mockResolvedValueOnce({ ...panel, userId: 13 });
  // 先打开新账号，等新面板完成再返回旧结果。
  await view.setProps({
    row: { id: 13, status: 'NORMAL', realname: '合成新目标' },
  });
  await flushPromises();
  finish();
  await flushPromises();
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  expect(view.find('[data-testid=direct-back]').exists()).toBe(false);
  expect((field('reason').element as HTMLTextAreaElement).value).toBe('');
  expect(api.ApplyDirect).not.toHaveBeenCalled();
});

// 未知写入结果只能按原申请重试，不能返回生成另一份申请。
it('已提交但回执丢失时不得返回编辑', async () => {
  api.ApplyDirect.mockRejectedValue(new Error('模拟回执丢失'));
  await preview();
  await field('confirm').trigger('click');
  await flushPromises();
  expect(field('issue').text()).toContain('按原申请重试');
  expect(view.find('[data-testid=direct-back]').exists()).toBe(false);
  await field('confirm').trigger('click');
  expect(api.ApplyDirect).toHaveBeenCalledTimes(2);
  expect(api.ApplyDirect).toHaveBeenNthCalledWith(
    2,
    api.PreviewDirect.mock.calls[0]?.[0],
  );
});

// 只触发权限抽屉的手动刷新，不重载浏览器或重建会话。
async function refreshAccess() {
  await view.get('[data-testid=access-refresh]').trigger('click');
  await flushPromises();
}

// 继续编辑必须保持原草稿；明确放弃才重读当前账号，不关闭抽屉。
it('抽屉主动刷新有草稿时先确认，继续不重读，放弃才清空', async () => {
  await refreshAccess();
  expect(api.ReadAccess).toHaveBeenCalledOnce();
  expect(view.get('dialog').element.open).toBe(true);
  await view.get('[data-testid=grant-continue]').trigger('click');
  expect((field('reason').element as HTMLTextAreaElement).value).toBe(
    ' 临时排班 ',
  );
  // 再次刷新并主动放弃。
  await refreshAccess();
  await view.get('[data-testid=grant-discard]').trigger('click');
  await flushPromises();
  expect(api.ReadAccess).toHaveBeenCalledTimes(2);
  expect(view.emitted('close')).toBeUndefined();
  expect((field('reason').element as HTMLTextAreaElement).value).toBe('');
  expect(api.PreviewDirect).not.toHaveBeenCalled();
  expect(api.ApplyDirect).not.toHaveBeenCalled();
});

// 结果未知时点击刷新不能丢失冻结的原请求，也不能自动再写。
it.each([new Error('模拟回执中断'), { code: 503 }])(
  '抽屉主动刷新不得丢失原单重试 %#',
  async (failure) => {
    api.ApplyDirect.mockRejectedValueOnce(failure);
    await preview();
    await field('confirm').trigger('click');
    await flushPromises();
    expect(field('issue').text()).toContain('按原申请重试');
    await refreshAccess();
    expect(api.ReadAccess).toHaveBeenCalledOnce();
    expect(api.ApplyDirect).toHaveBeenCalledOnce();
    // 只有再次确认才按原文重试，成功后正常回读。
    await field('confirm').trigger('click');
    await flushPromises();
    expect(api.ApplyDirect).toHaveBeenNthCalledWith(
      2,
      api.PreviewDirect.mock.calls[0]?.[0],
    );
    expect(api.ReadAccess).toHaveBeenCalledTimes(2);
  },
);

// 面板目标变更后仍然允许主动读取未改动的新目标。
it('抽屉主动刷新未修改的新目标无需确认', async () => {
  api.ReadAccess.mockResolvedValue({ ...panel, userId: 13 });
  await view.setProps({
    row: { id: 13, status: 'NORMAL', realname: '合成新目标' },
  });
  await flushPromises();
  await refreshAccess();
  expect(api.ReadAccess).toHaveBeenCalledTimes(3);
  expect(api.ReadAccess).toHaveBeenLastCalledWith({ userId: 13 });
  expect(view.get('dialog').element.open).toBe(false);
  expect(api.ApplyDirect).not.toHaveBeenCalled();
});

// 草稿确认框不能阻挡更换目标后的清场。
it('抽屉主动刷新待确认时更换目标，旧草稿和弹窗均消失', async () => {
  await refreshAccess();
  expect(view.get('dialog').element.open).toBe(true);
  api.ReadAccess.mockResolvedValueOnce({ ...panel, userId: 13 });
  await view.setProps({
    row: { id: 13, status: 'NORMAL', realname: '合成新目标' },
  });
  await flushPromises();
  expect(view.get('dialog').element.open).toBe(false);
  expect((field('reason').element as HTMLTextAreaElement).value).toBe('');
  expect(api.ApplyDirect).not.toHaveBeenCalled();
});

// 已取消刷新不能改变后续关闭意图，同一预览仍可退回保留原输入。
it('取消主动刷新后仍可返回修改并显式关闭', async () => {
  api.PreviewDirect.mockResolvedValueOnce({ ...impact, ...earlier });
  await preview();
  await refreshAccess();
  await view.get('dialog').trigger('keydown', { key: 'Escape' });
  await field('back').trigger('click');
  expect((field('reason').element as HTMLTextAreaElement).value).toBe(
    ' 临时排班 ',
  );
  // 再次由关闭按钮明确放弃，不执行之前取消的刷新。
  await field('dismiss').trigger('click');
  await view.get('[data-testid=grant-discard]').trigger('click');
  expect(view.emitted('close')).toHaveLength(1);
  expect(api.ReadAccess).toHaveBeenCalledOnce();
  expect(api.ApplyDirect).not.toHaveBeenCalled();
});

// 失权必须清除原单、编辑器和确认框，不允许从旧草稿继续。
it('原单重试遇到失权先清场，不经过主动刷新确认', async () => {
  api.ApplyDirect.mockRejectedValueOnce({ code: 503 }).mockRejectedValueOnce({
    code: 403,
  });
  await preview();
  await field('confirm').trigger('click');
  await flushPromises();
  expect(
    view.get('[data-testid=access-refresh]').attributes('disabled'),
  ).toBeDefined();
  await field('confirm').trigger('click');
  await flushPromises();
  // 只保留失权提示和独立回读入口。
  expect(view.find('[data-testid=access-current]').exists()).toBe(false);
  expect(view.find('[data-testid=direct-confirm]').exists()).toBe(false);
  expect(view.find('dialog').exists()).toBe(false);
  expect(
    view.get('[data-testid=access-refresh]').attributes('disabled'),
  ).toBeUndefined();
});
