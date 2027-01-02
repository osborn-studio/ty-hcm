// 在内存 DOM 运行本人入口和真实资料组件，外层布局及网络由测试替代。
import { createApp, nextTick } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import { closeToast, useToast } from '../../../../components/os/toast';
import { closeLayer, countLayers } from '../../../../layouts/back/layers';
import MyEntry from '../index.vue';

const self = vi.hoisted(() => ({
  ListMyEntries: vi.fn(),
  ReadMyEntryStatus: vi.fn(),
  ReadMyEntry: vi.fn(),
  SaveMyEntry: vi.fn(),
  DeclareMyEntry: vi.fn(),
  AnswerMyEntry: vi.fn(),
  UploadMyEntryPhoto: vi.fn(),
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  ...(await import('../../../../api/composables/personnel-labels')),
  ...(await import('../../../../stores/personnel')),
  usePersonnel: () => ({ self }),
  personnelPaging: () => ({ page: 1, pageSize: 20 }),
}));

// 框架只提供页面插槽、全局提示与登录后的有效路由。
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<section><slot /></section>' },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({ accessToken: '虚构登录' }),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  onBeforeRouteLeave: vi.fn(),
}));
vi.mock('ant-design-vue', () => ({
  Modal: { props: ['open'], template: '<aside v-if="open"><slot /></aside>' },
  Button: { template: '<button><slot /></button>' },
  CheckboxGroup: { template: '<div><slot /></div>' },
  Checkbox: {
    props: ['checked'],
    emits: ['update:checked'],
    template: `<label><input type="checkbox" :checked="checked" @change="$emit('update:checked', $event.target.checked)" /><slot /></label>`,
  },
}));

// 是不是在飞书手机里，由每条测试自己定。
const host = vi.hoisted(() => ({ inside: false }));
vi.mock('#/stores/feishu/phone', async () => {
  const { ref } = await import('vue');
  return {
    barTitle: ref(''),
    isFeishuPhone: () => host.inside,
    useFeishuPhone: () => ref(host.inside),
  };
});

// 原件查看另有测试，这里只留名称。
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelPhoto: { props: ['label'], template: '<button>{{label}}</button>' },
}));

const root = document.createElement('div');
document.body.append(root);
let app: ReturnType<typeof createApp>;
afterEach(() => {
  app.unmount();
  closeToast();
  host.inside = false;
  Reflect.deleteProperty(document, 'hidden');
  vi.resetAllMocks();
});

// 本人入口只读这一张虚构单据。
async function render(row: object, failure?: string) {
  self.ListMyEntries.mockResolvedValue({ items: [{ caseId: '001' }] });
  self.ReadMyEntryStatus.mockResolvedValue({
    caseId: '001',
    accessState: 'WRITABLE',
  });
  self.ReadMyEntry.mockResolvedValue({ caseId: '001', ...row });
  app = createApp(MyEntry);
  for (const name of ['a-space', 'a-select'])
    app.component(name, { template: '<div><slot /></div>' });
  app.component('a-input', {
    props: ['value'],
    emits: ['update:value'],
    template: `<input :value="value" @input="$emit('update:value',$event.target.value)" />`,
  });
  app.component('a-button', { template: '<button><slot /></button>' });
  app.mount(root);
  await (failure
    ? vi.waitFor(() => expect(root.textContent).toContain(failure))
    : vi.waitFor(() =>
        expect(root.querySelector('[aria-busy], [role=alert]')).toBeNull(),
      ));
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
  const kept = root.querySelectorAll('ul[aria-label="myEntry.unchanged"] li');
  expect(kept).toHaveLength(1);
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
    expect(root.textContent).toContain('osMine.wrongUnknown'),
  );
  expect(self.SaveMyEntry).toHaveBeenCalledOnce();
  expect(root.querySelector('[data-entry="BANK_CARD"]')).toBeNull();
  expect(input.value).toBe('合成填报员');
  self.SaveMyEntry.mockResolvedValueOnce({});
  self.ReadMyEntry.mockResolvedValueOnce({
    ...form,
    caseId: '001',
    values: { name: '合成填报员' },
  });
  await click('myEntry.nextUpload');
  await vi.waitFor(() =>
    expect(root.querySelector('[data-entry="BANK_CARD"]')).toBeTruthy(),
  );
  expect(self.SaveMyEntry).toHaveBeenCalledTimes(2);
  expect(useToast().toast.value?.text).toBe('osMine.savedToast');
});

// 已入职和已终止以本人接口重新下发的金额与报到事实为准。
it('完成后展示获权时薪，不能继续提交', async () => {
  await render({
    stage: 'COMPLETED',
    offer: { amount: '32.00', currency: 'CNY', unit: 'HOUR' },
  });
  expect(root.textContent).toContain(
    '32.00 personnelDetail.yuan/personnelDetail.hour',
  );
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

// 改写输入框内容，与真人输入走同一个事件。
async function type(key: string, value: string) {
  const input = root.querySelector<HTMLInputElement>(
    `[data-entry="${key}"] input`,
  );
  if (!input) throw new Error('缺少输入框');
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await nextTick();
  return input;
}

// 首页的每一组都按标题找，不靠先后顺序。
function group(name: string) {
  return [...root.querySelectorAll(`ul[aria-label="${name}"] > li`)];
}

const fresh = {
  actions: ['SAVE', 'SUBMIT'],
  stage: 'FILL',
  allowed: [
    'name',
    'phone',
    'identity.kind',
    'identity.photo',
    'bank.photo',
    'registration',
  ],
  offer: { start: '2027-01-11', names: { company: '虚构公司' } },
};

it('首页写清一共几项、交了几项、还差什么，没交齐时写出还差几项', async () => {
  await render({
    ...fresh,
    values: { name: '虚构甲', 'identity.kind': 'CN_ID' },
    materials: [{ category: 'ID_FRONT', sequence: 1, status: 'SUBMITTED' }],
  });
  expect(root.querySelectorAll('h1')).toHaveLength(1);
  expect(root.querySelector('h1')?.textContent).toBe(
    'osMine.welcome:虚构甲,虚构公司',
  );
  expect(root.textContent).toContain('osMine.counted:4,1,3');
  const bar = root.querySelector('[role=progressbar]');
  expect(bar?.getAttribute('aria-valuenow')).toBe('1');
  expect(bar?.getAttribute('aria-valuemax')).toBe('4');
  expect(group('osMine.todo')).toHaveLength(3);
  expect(group('osMine.todo')[0]?.textContent).toContain(
    'osMine.lacking:myEntry.phone',
  );
  expect(group('osMine.done')[0]?.textContent).toContain('osMine.handed');
  expect(group('osMine.optional')).toHaveLength(1);
  expect(root.textContent).toContain('osMine.remaining:3');
  expect(root.textContent).not.toContain('myEntry.review');
});

// 护照和身份证要拍的不一样，类型没定时先不让拍。
it('证件类型没定时不让拍证件，银行卡照片可以先交', async () => {
  await render(fresh);
  const front = root.querySelector('[data-entry="ID_FRONT"]');
  expect(front?.textContent).toContain('osMine.kindFirst');
  expect(front?.querySelector('input[type=file]')).toBeNull();
  const card = root.querySelector('[data-entry="BANK_CARD"]');
  expect(card?.querySelector('input[type=file]')).toBeTruthy();
});

it('填错时在那一项下面说清怎么改，焦点带过去，改对就撤下', async () => {
  await render(fresh);
  await click('myEntry.startFill');
  const input = await type('phone', '12');
  self.SaveMyEntry.mockRejectedValueOnce({ code: 400 });
  const shown = vi.spyOn(Element.prototype, 'scrollIntoView');
  await click('myEntry.save');
  const field = root.querySelector('[data-entry="phone"]');
  await vi.waitFor(() =>
    expect(field?.textContent).toContain('osMine.phoneLength'),
  );
  expect(document.activeElement).toBe(input);
  // 页面停在出错的那一项，不能又被带回上方的说明。
  await nextTick();
  expect(shown.mock.contexts.at(-1)).toBe(field);
  shown.mockRestore();
  expect(input.getAttribute('aria-invalid')).toBe('true');
  expect(root.textContent).toContain('osMine.wrongItems:1');
  // 没填的其他项不跟着标红。
  expect(root.textContent).not.toContain('osMine.blank');
  await type('phone', '13900000079');
  expect(field?.textContent).not.toContain('osMine.phoneLength');
  expect(root.textContent).not.toContain('osMine.wrong');
});

it('断网后说明内容还在，查明没有送到可以再送一次', async () => {
  await render(fresh);
  await click('myEntry.startFill');
  const input = await type('name', '虚构甲');
  self.SaveMyEntry.mockRejectedValueOnce(new Error('断网'));
  await click('myEntry.save');
  await vi.waitFor(() => expect(root.textContent).toContain('osMine.noReply'));
  expect(input.value).toBe('虚构甲');
  await click('myEntry.query');
  await vi.waitFor(() =>
    expect(root.textContent).toContain('osMine.notReceived'),
  );
  self.SaveMyEntry.mockResolvedValueOnce({});
  await click('osMine.resend');
  await vi.waitFor(() =>
    expect(useToast().toast.value?.text).toBe('osMine.savedToast'),
  );
  expect(self.SaveMyEntry).toHaveBeenCalledTimes(2);
  expect(root.textContent).not.toContain('osMine.notReceived');
});

it('在别处改过时并排列出不同的几项，保留本人填的才继续', async () => {
  await render({ ...fresh, version: '01' });
  await click('myEntry.startFill');
  await type('name', '虚构甲');
  self.SaveMyEntry.mockRejectedValueOnce({ code: 409 });
  self.ReadMyEntry.mockResolvedValue({
    ...fresh,
    caseId: '001',
    version: '02',
    values: { name: '虚构乙' },
  });
  await click('myEntry.save');
  await vi.waitFor(() =>
    expect(root.textContent).toContain('osMine.conflictTitle'),
  );
  const pair = [...root.querySelectorAll('.entry-conflict dd')];
  expect(pair.map((cell) => cell.textContent)).toEqual(['虚构乙', '虚构甲']);
  await click('myEntry.retain');
  expect(root.textContent).not.toContain('osMine.conflictTitle');
  const input = root.querySelector<HTMLInputElement>('[data-entry=name] input');
  expect(input?.value).toBe('虚构甲');
});

it('交上去以后能看到交了什么、到哪一步、要不要补交', async () => {
  await render({
    stage: 'VERIFY',
    message: '等待 HR 核验',
    values: { name: '虚构甲', 'bank.photo': '1' },
    records: [{ at: '2027-01-03T09:00:00+08:00', action: 'SUBMIT' }],
  });
  expect(root.querySelector('h1')?.textContent).toBe('myEntry.verifyPrompt');
  expect(root.textContent?.split('myEntry.verifyPrompt')).toHaveLength(2);
  expect(root.textContent).toContain('osMine.noMore');
  expect(root.textContent).toContain('虚构甲');
  expect(root.textContent).toContain('myEntry.BANK_CARD 1');
  expect(root.textContent).toContain('2027-01-03 09:00');
  expect(root.querySelector('[aria-current=step]')?.textContent).toContain(
    'myEntry.verify',
  );
  expect(root.querySelector('input')).toBeNull();
});

it('提交前有一页核对，勾选声明之前写明为什么不能交', async () => {
  await render({
    actions: ['SAVE', 'SUBMIT'],
    stage: 'FILL',
    allowed: ['name'],
    values: { name: '虚构甲' },
  });
  await click('myEntry.review');
  expect(root.textContent).toContain('osMine.reviewHint');
  expect(root.textContent).toContain('osMine.agreeFirst');
  root.querySelector<HTMLInputElement>('input[type=checkbox]')?.click();
  await nextTick();
  expect(root.textContent).not.toContain('osMine.agreeFirst');
  self.DeclareMyEntry.mockResolvedValueOnce({});
  self.ReadMyEntry.mockResolvedValue({ caseId: '001', stage: 'VERIFY' });
  await click('myEntry.submit');
  const dialog = root.querySelector('aside');
  expect(dialog?.textContent).toContain('myEntry.submitNote');
});

// 没有单据和没读到单据是两回事。
it('没有要办的入职和没有读取成功分开说', async () => {
  await render({});
  app.unmount();
  self.ListMyEntries.mockResolvedValue({ items: [] });
  app = createApp(MyEntry);
  app.mount(root);
  await vi.waitFor(() => expect(root.textContent).toContain('myEntry.empty'));
  app.unmount();
  self.ListMyEntries.mockRejectedValue(new Error('断网'));
  app = createApp(MyEntry);
  app.mount(root);
  await vi.waitFor(() =>
    expect(root.querySelector('[role=alert]')?.textContent).toContain(
      'os.state.failed:osMine.formName',
    ),
  );
  expect(root.textContent).toContain('os.retry');
  expect(root.textContent).not.toContain('myEntry.empty');
});

// 打勾只表示办完，走过去但没填的不算。往后走会先保存。
it('没填完就往后走时，前一步不打勾，填齐了才打勾', async () => {
  const form = {
    actions: ['SAVE', 'SUBMIT'],
    stage: 'FILL',
    allowed: ['phone', 'bank.photo'],
  };
  await render(form);
  const first = () => root.querySelector('.os-steps-list li')?.className;
  await click('myEntry.startFill');
  await click('myEntry.BANK_CARD');
  expect(first()).toBe('os-step-wait');
  await click('myEntry.phone');
  const phone = root.querySelector<HTMLInputElement>('#entry-phone');
  if (!phone) throw new Error('缺少手机号输入框');
  phone.value = '13900000079';
  phone.dispatchEvent(new Event('input'));
  self.SaveMyEntry.mockResolvedValueOnce({});
  self.ReadMyEntry.mockResolvedValueOnce({
    ...form,
    caseId: '001',
    values: { phone: '+8613900000079' },
  });
  await click('myEntry.nextUpload');
  await vi.waitFor(() => expect(first()).toBe('os-step-done'));
});

/** 切到别的应用再回来。 */
async function away() {
  for (const hidden of [true, false]) {
    Object.defineProperty(document, 'hidden', {
      configurable: true,
      value: hidden,
    });
    document.dispatchEvent(new Event('visibilitychange'));
    await new Promise((resolve) => setTimeout(resolve));
  }
}

/** 在手机号里填一个虚构号码。 */
async function typePhone() {
  const input = root.querySelector<HTMLInputElement>(
    '[data-entry="phone"] input',
  );
  if (!input) throw new Error('没有手机号');
  input.value = '13900000000';
  input.dispatchEvent(new Event('input'));
  await nextTick();
}
const filling = {
  actions: ['SAVE', 'SUBMIT'],
  allowed: ['phone'],
  stage: 'FILL',
};

it('飞书手机里切到后台自动存一次，回来说一声，内容还在', async () => {
  host.inside = true;
  await render(filling);
  await click('myEntry.startFill');
  await typePhone();
  self.SaveMyEntry.mockResolvedValue({ version: '03' });
  self.ReadMyEntry.mockResolvedValue({
    ...filling,
    caseId: '001',
    values: { phone: '13900000000' },
    version: '03',
  });
  await away();
  await vi.waitFor(() =>
    expect(useToast().toast.value?.text).toBe('osMine.autosaved'),
  );
  expect(self.SaveMyEntry).toHaveBeenCalledOnce();
  expect(root.querySelector<HTMLInputElement>('input')?.value).toBe(
    '13900000000',
  );
  // 已经存好，再切走不重复存。
  await away();
  expect(self.SaveMyEntry).toHaveBeenCalledOnce();
});

it('自动保存没成功时说明原因，填的内容还在', async () => {
  host.inside = true;
  await render(filling);
  await click('myEntry.startFill');
  await typePhone();
  self.SaveMyEntry.mockRejectedValue(new Error('断网'));
  await away();
  await vi.waitFor(() =>
    expect(useToast().toast.value?.text).toBe('osMine.autosaveFailed'),
  );
  expect(root.textContent).toContain('osMine.noReply');
  expect(root.querySelector<HTMLInputElement>('input')?.value).toBe(
    '13900000000',
  );
});

it('普通浏览器切换标签页时不自动保存', async () => {
  await render(filling);
  await click('myEntry.startFill');
  await typePhone();
  await away();
  expect(self.SaveMyEntry).not.toHaveBeenCalled();
});

it('补交时有没保存的内容，返回键先提醒，不直接退出', async () => {
  await render({ ...filling, actions: ['SAVE', 'SUPPLEMENT'] });
  expect(countLayers()).toBe(0);
  await typePhone();
  await vi.waitFor(() => expect(countLayers()).toBe(1));
  closeLayer();
  await vi.waitFor(() =>
    expect(root.querySelector('aside')?.textContent).toBeTruthy(),
  );
  expect(root.querySelector<HTMLInputElement>('input')?.value).toBe(
    '13900000000',
  );
});
