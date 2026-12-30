// 在内存 DOM 运行本人入口和真实资料组件，外层布局及网络由测试替代。
import { createApp, nextTick } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import MyEntry from '../index.vue';

const self = vi.hoisted(() => ({
  ListMyEntries: vi.fn(),
  ReadMyEntryStatus: vi.fn(),
  ReadMyEntry: vi.fn(),
  SaveMyEntry: vi.fn(),
  AnswerMyEntry: vi.fn(),
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  ...(await import('../../../../stores/personnel')),
  usePersonnel: () => ({ self }),
  personnelPaging: () => ({ page: 1, pageSize: 20 }),
}));

// 框架只提供页面插槽、全局提示与登录后的有效路由。
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<section><slot /></section>' },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  onBeforeRouteLeave: vi.fn(),
}));
vi.mock('ant-design-vue', () => ({
  Modal: { props: ['open'], template: '<aside v-if="open"><slot /></aside>' },
  Alert: { props: ['message'], template: '<p>{{message}}</p>' },
  CheckboxGroup: { template: '<div><slot /></div>' },
  Checkbox: { template: '<label><slot /></label>' },
  notification: { success: vi.fn() },
}));

// 保留本人页的待办、资料录入、缺项和空白状态。
vi.mock('#/views/app/personnel/shared', async () => {
  const { default: PersonnelState } = await import(
    '../../personnel/shared/personnel-state.vue'
  );
  const blank = { template: '<div />' };
  return {
    PersonnelSteps: blank,
    PersonnelCompare: blank,
    PersonnelHistory: blank,
    PersonnelTag: blank,
    PersonnelReason: blank,
    PersonnelPhoto: blank,
    PersonnelUpload: { template: '<button>上传</button>' },
    PersonnelState,
  };
});

const root = document.createElement('div');
let app: ReturnType<typeof createApp>;
afterEach(() => app.unmount());

// 本人入口只读这一张虚构单据。
async function render(row: object, failure?: string) {
  self.ListMyEntries.mockResolvedValue({ items: [{ caseId: '001' }] });
  self.ReadMyEntryStatus.mockResolvedValue({
    caseId: '001',
    accessState: 'WRITABLE',
  });
  self.ReadMyEntry.mockResolvedValue({ caseId: '001', ...row });
  app = createApp(MyEntry);
  for (const name of ['a-card', 'a-space', 'a-tag', 'a-select']) {
    app.component(name, {
      template: '<div><slot name="title"/><slot /></div>',
    });
  }
  app.component('a-input', {
    props: ['value'],
    emits: ['update:value'],
    template: `<input :value="value" @input="$emit('update:value',$event.target.value)" />`,
  });
  app.component('a-button', { template: '<button><slot /></button>' });
  app.mount(root);
  await (failure
    ? vi.waitFor(() => expect(root.textContent).toContain(failure))
    : vi.waitFor(() => expect(root.querySelector('header')).toBeTruthy()));
}

// 通过可见文字触发步骤和缺项按钮。
async function click(label: string) {
  const button = [...root.querySelectorAll('button')].find(
    (item) => item.textContent?.trim() === label,
  );
  expect(button).toBeDefined();
  button?.click();
  await nextTick();
}

it('待办进入资料页后点击缺交照片，直接定位到对应材料', async () => {
  await render({
    actions: ['SAVE', 'SUBMIT'],
    stage: 'FILL',
    allowed: ['phone', 'bank.photo'],
  });
  await click('myEntry.startFill');
  expect(root.querySelector('[data-entry="phone"] input')).toBeTruthy();
  await click('myEntry.BANK_CARD');
  expect(root.querySelector('[data-entry="BANK_CARD"] button')).toBeTruthy();
});

it('已报到日期受阻只显示人事提示，取消后不再出现旧资料', async () => {
  await render({
    stage: 'DATE_BLOCKED',
    message: '已报到，公司正在核实入职日期',
  });
  expect(root.textContent).toContain('已报到，公司正在核实入职日期');
  expect(root.querySelector('input')).toBeNull();
});

it('取消状态不能展示草稿、办理意见或旧工资', async () => {
  await render({ stage: 'CANCELLED', message: '这次入职已取消' });
  expect(root.textContent).toContain('这次入职已取消');
  expect(root.textContent).not.toMatch(
    /myEntry\.(audience|offer|personal|submit)/,
  );
});

// 在职员工只需核对在用照片时仍须看到对应材料名，不能出现补拍按钮。
it('只有只读照片需重认时显示已交材料，其他已通过项只显示一遍', async () => {
  await render({
    stage: 'SUPPLEMENT',
    actions: ['SUPPLEMENT', 'DISPUTE'],
    mode: 'SELF',
    values: { name: '合成甲', 'bank.photo': '1' },
    reasons: { 'bank.photo': '在用照片已变化' },
    confirm: { 'bank.photo': '001' },
  });
  expect(root.textContent).toContain('myEntry.BANK_CARD 1');
  expect(root.querySelector('[data-entry="BANK_CARD"] button')).toBeNull();
  expect(root.querySelectorAll('table.tasks tbody tr')).toHaveLength(1);
});

// 下一步先保存本次填写，失败不进入上传页。
it('下一步先保存本人草稿，失败保留输入，成功才展示上传控件', async () => {
  const form = {
    actions: ['SAVE', 'SUBMIT'],
    stage: 'FILL',
    allowed: ['name', 'bank.photo'],
  };
  await render(form);
  await click('myEntry.startFill');
  const input = root.querySelector<HTMLInputElement>(
    '[data-entry="name"] input',
  );
  if (!input) throw new Error('缺少本人姓名输入框');
  input.value = '合成填报员';
  input.dispatchEvent(new Event('input'));
  self.SaveMyEntry.mockRejectedValueOnce({ code: 400 });
  await click('myEntry.nextUpload');
  await vi.waitFor(() =>
    expect(root.textContent).toContain('personnel.error400'),
  );
  expect(self.SaveMyEntry).toHaveBeenCalledOnce();
  expect(root.querySelector('tr[data-entry="BANK_CARD"]')).toBeNull();
  expect(input.value).toBe('合成填报员');
  self.SaveMyEntry.mockResolvedValueOnce({});
  self.ReadMyEntry.mockResolvedValueOnce({
    ...form,
    caseId: '001',
    values: { name: '合成填报员' },
  });
  await click('myEntry.nextUpload');
  await vi.waitFor(() =>
    expect(root.querySelector('tr[data-entry="BANK_CARD"]')).toBeTruthy(),
  );
  expect(self.SaveMyEntry).toHaveBeenCalledTimes(2);
});

// 已入职和已终止以本人接口重新下发的金额与报到事实为准。
it('完成后展示获权时薪，不能继续提交', async () => {
  await render({
    stage: 'COMPLETED',
    offer: { amount: '32.00', currency: 'CNY', unit: 'HOUR' },
  });
  expect(root.textContent).toContain('32.00 CNY/myEntry.hour');
  expect(root.textContent).not.toContain('myEntry.startFill');
});

// 回读会替换带版本键的核对窗，不能依赖已卸载子组件的关闭事件。
it('本人重填确认成功后新版本仍可提出异议，但核对窗不再弹出', async () => {
  const actions = ['CONFIRM', 'DISPUTE'];
  await render({ version: '01', actions });
  self.AnswerMyEntry.mockResolvedValue({ version: '02' });
  self.ReadMyEntry.mockResolvedValue({
    caseId: '001',
    version: '02',
    staff: '00059', // 区分新版本的受理结果和旧确认窗口
    actions: ['DISPUTE'],
  });
  await click('myEntry.confirm');
  await vi.waitFor(() => expect(root.textContent).toContain('00059'));
  expect(self.AnswerMyEntry).toHaveBeenCalledTimes(1);
  expect(root.querySelector('aside')).toBeNull();
});

// 原单已失权不能再提供会落到其他单的重试，回首页须由本人明确选择。
it('原单失权后只允许明确返回我的入职，不能重试到另一张单', async () => {
  self.ReadMyEntry.mockRejectedValueOnce({ code: 403 });
  await render({ staff: '00059' }, 'myEntry.denied');
  expect(root.textContent).not.toContain('personnel.retry');
  expect(root.textContent).not.toContain('00059');
  await click('myEntry.back');
  await vi.waitFor(() => expect(root.textContent).toContain('00059'));
});
