// 入职详情页面：页头、步骤、资料清单、权限内的动作和重读。
import { createApp, h, nextTick, reactive } from 'vue';

import { beforeEach, expect, it, vi } from 'vitest';

import EntryDetail from './entry-detail.vue';

const port = vi.hoisted(() => ({
  read: vi.fn(),
  open: vi.fn(),
  act: vi.fn(),
  close: vi.fn(),
}));
// 直接用真实中文，核对员工看到的句子。
vi.mock('@vben/locales', async () => {
  // 一份词条的全部内容
  const load = async (name: string) => {
    const file = await import(`../../../locales/langs/zh-CN/${name}.json`);
    return file.default;
  };
  const names = ['osEntry', 'personnelEntry', 'myEntry', 'personnel', 'os'];
  const files = Object.fromEntries(
    await Promise.all(names.map(async (name) => [name, await load(name)])),
  );
  const $t = (key: string, values: Record<string, string> = {}) => {
    let found: unknown = files;
    for (const part of key.split('.'))
      found = (found as Record<string, unknown>)?.[part];
    return String(found ?? key).replaceAll(
      /\{(\w+)\}/g,
      (_, name) => values[name] ?? '',
    );
  };
  return { $t };
});
vi.mock('@vben/common-ui', () => ({
  useVbenDrawer: () => [
    {
      props: ['title'],
      template: '<div class="side"><header>{{ title }}</header><slot/></div>',
    },
    { open: port.open },
  ],
}));
vi.mock('#/api', () => ({
  personnelLabel: (_: string, value: string) => value,
  // 读取要直说没读到，只有提交才叫人先核对。
  personnelMessage: (_: unknown, silent?: string) =>
    silent === 'failed' ? '读取未成功' : '先核对',
  usePersonnel: () => ({
    verify: {
      AckEntryMaterialView: vi.fn(),
      ReadEntryVerification: port.read,
      ViewEntryMaterial: vi.fn(),
    },
  }),
}));
vi.mock('./verify/display', () => ({
  verificationTime: (at?: string) => at?.slice(0, 16).replace('T', ' '),
}));
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelHistory: {
    props: ['rows'],
    template:
      '<div class="records"><p v-for="row in rows">{{ row.at }} {{ row.action }}</p></div>',
  },
  PersonnelPhoto: {
    props: ['label'],
    template: '<button>{{ label }}</button>',
  },
  PersonnelState: {
    props: ['message', 'state'],
    template:
      '<div><p v-if="state !== `ready`" class="state">{{ state }} {{ message }}</p><slot v-else/></div>',
  },
  PersonnelTag: { props: ['value'], template: '<i>{{ value }}</i>' },
}));

beforeEach(() => vi.clearAllMocks());

// 清单行和动作由父页面给，详情自己只按单号读取。
function mount(row: object, actions: string[] = [], drawer = false) {
  const props = reactive({ row: { caseId: '9', ...row }, version: 1 });
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({
    render: () =>
      h(EntryDetail, {
        ...props,
        allow: () => actions,
        drawer,
        onAct: port.act,
        onClose: port.close,
      }),
  });
  app.config.globalProperties.$t = (key: string) => key;
  app.component('AButton', {
    props: ['danger', 'type'],
    template: '<button :data-type="type"><slot/></button>',
  });
  app.mount(host);
  const done = () => {
    app.unmount();
    host.remove();
  };
  return { done, host, props };
}

const row = {
  effectiveOn: '2027-02-01',
  employeeName: '虚构甲',
  positionName: '店员',
  progress: '待核验',
  situation: '核验资料，待补：入职登记表（没签字）',
  storeName: '一店',
  tab: '等 HR 核验',
  waiting: '经办 HR',
};

// 页头写谁、哪个岗位、哪天到岗，主按钮只有一个。
it('页头写清人、岗位和到岗日，主按钮是核验', async () => {
  port.read.mockResolvedValue({ progress: '待核验', stage: 'VERIFY' });
  const page = mount(row, ['VERIFY', 'SUBMIT', 'EDIT_JOB', 'CANCEL', 'VIEW']);
  await vi.waitFor(() => expect(page.host.textContent).toContain('入职资料'));
  expect(page.host.querySelectorAll('h1')).toHaveLength(1);
  expect(page.host.querySelector('h1')?.textContent).toBe('虚构甲入职');
  expect(page.host.textContent).toContain('一店 · 店员，2027-02-01 到岗');
  const main = page.host.querySelectorAll<HTMLElement>('[data-type=primary]');
  expect(main).toHaveLength(1);
  expect(main[0]?.textContent?.trim()).toBe('核验');
  main[0]?.click();
  expect(port.act).toHaveBeenCalledWith('VERIFY', page.props.row);
  expect(port.read).toHaveBeenCalledWith({ caseId: '9', purpose: 'DETAIL' });
  page.done();
});

// 已交和要补的分开写，原因跟着那一项。
it('资料清单写清交了什么和要补什么', async () => {
  port.read.mockResolvedValue({ progress: '待核验', stage: 'VERIFY' });
  const page = mount(row);
  await vi.waitFor(() => expect(page.host.textContent).toContain('入职资料'));
  const items = [...page.host.querySelectorAll('li.os-row')].map((item) =>
    item.textContent?.replaceAll(/\s+/g, ''),
  );
  expect(items).toEqual([
    '个人信息已交',
    '联系方式已交',
    '银行卡已交',
    '证件照片已交',
    '入职登记表要补交没签字',
  ]);
  page.done();
});

// 办理后重新读到的进度已经变了，清单上的旧说明不能再用。
it('清单重读后详情跟着重读，进度变了就不用旧说明', async () => {
  port.read
    .mockResolvedValueOnce({ progress: '待核验', stage: 'VERIFY' })
    .mockResolvedValueOnce({ progress: '审批中', stage: 'PENDING' });
  const page = mount(row);
  await vi.waitFor(() => expect(page.host.textContent).toContain('没签字'));
  page.props.version++;
  await vi.waitFor(() => expect(page.host.textContent).toContain('审批中'));
  expect(page.host.textContent).not.toContain('没签字');
  expect(port.read).toHaveBeenCalledTimes(2);
  page.done();
});

// 先发出的读取后到，不能盖掉新结果。
it('迟到的旧结果不覆盖新结果', async () => {
  let late: (value: object) => void = () => {};
  port.read
    .mockReturnValueOnce(new Promise((resolve) => (late = resolve)))
    .mockResolvedValueOnce({ progress: '审批中', stage: 'PENDING' });
  const page = mount({ ...row, progress: '审批中' });
  page.props.version++;
  await vi.waitFor(() => expect(port.read).toHaveBeenCalledTimes(2));
  await vi.waitFor(() => expect(page.host.textContent).toContain('入职资料'));
  late({ progress: '旧进度', stage: 'VERIFY' });
  await nextTick();
  await nextTick();
  expect(page.host.textContent).not.toContain('旧进度');
  page.done();
});

// 重读失败可能是权限没了，旧的证卡和安排不能留在页面上。
it('重读失败时清掉原来的内容', async () => {
  port.read
    .mockResolvedValueOnce({
      names: { company: '虚构公司' },
      progress: '待核验',
      stage: 'VERIFY',
    })
    .mockRejectedValueOnce(new Error('403'));
  const page = mount(row);
  await vi.waitFor(() => expect(page.host.textContent).toContain('虚构公司'));
  page.props.version++;
  await vi.waitFor(() => expect(page.host.textContent).toContain('读取未成功'));
  expect(page.host.textContent).not.toContain('虚构公司');
  page.done();
});

// 没有返回安排时不留空标题，也不写成没有记录。
it('没有返回用工安排时不显示这一段', async () => {
  port.read.mockResolvedValue({ progress: '待核验', stage: 'VERIFY' });
  const page = mount(row);
  await vi.waitFor(() => expect(page.host.textContent).toContain('入职资料'));
  const titles = [...page.host.querySelectorAll('h3')].map(
    (item) => item.textContent,
  );
  expect(titles).not.toContain('用工安排');
  page.done();
});

// 取消后只看保留的原件和清除日期，号码清除后不再出现。
it('取消的单子写明已取消，列出保留和清除的资料', async () => {
  port.read.mockResolvedValue({
    cleared: { 'bank.number': '已清除 2027-01-02' },
    originals: [{ assetId: '1', category: 'ID_BOTH', edition: '2' }],
    progress: '已取消',
    stage: 'CANCELLED',
    values: { 'bank.number': '622200', 'identity.kind': 'CN_ID' },
  });
  const page = mount({ ...row, progress: '已取消', situation: '查看' });
  await vi.waitFor(() => expect(page.host.textContent).toContain('已清除'));
  expect(page.host.textContent).toContain('这张单已经取消');
  expect(page.host.textContent).toContain('银行卡号 · 已清除 2027-01-02');
  expect(page.host.textContent).toContain('身份证两面');
  expect(page.host.textContent).not.toContain('622200');
  expect(page.host.querySelector('.os-steps')).toBeNull();
  page.done();
});

// 从发起抽屉里看原单时用侧栏，草稿留在下面，只看不办。
it('侧栏方式标题放在 header 里，没有返回和办理按钮', async () => {
  port.read.mockResolvedValue({ progress: '待核验', stage: 'VERIFY' });
  const page = mount({}, [], true);
  await vi.waitFor(() => expect(page.host.textContent).toContain('入职资料'));
  expect(port.open).toHaveBeenCalledOnce();
  expect(page.host.querySelector('.side header')?.textContent).toBe('入职单');
  expect(page.host.querySelector('h1')).toBeNull();
  page.done();
});

// 打开后焦点进入详情，返回由父页面放回原按钮。
it('打开后焦点进入详情，点返回通知父页面', async () => {
  port.read.mockResolvedValue({ progress: '待核验', stage: 'VERIFY' });
  const page = mount(row);
  await nextTick();
  expect(document.activeElement).toBe(
    page.host.querySelector('[aria-label=入职单]'),
  );
  page.host.querySelector<HTMLElement>('.os-page-back')?.click();
  expect(port.close).toHaveBeenCalledOnce();
  page.done();
});
