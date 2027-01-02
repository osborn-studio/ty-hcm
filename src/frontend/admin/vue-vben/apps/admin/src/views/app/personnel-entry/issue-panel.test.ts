// 发起抽屉的展示：先写谁和哪天到岗，岗位带出的内容逐项列清，缺项能点过去。填写流程由 use-issue 的用例负责。
import { createApp, nextTick, ref } from 'vue';

import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import IssueDrawer from './issue-drawer.vue';

// 中文词条直接取语言文件，漏加的键会原样出现在页面上。
vi.mock('@vben/locales', async () => {
  const words: Record<string, unknown> = {
    os: await import('../../../locales/langs/zh-CN/os.json'),
    osEntry: await import('../../../locales/langs/zh-CN/osEntry.json'),
    personnel: await import('../../../locales/langs/zh-CN/personnel.json'),
    personnelEntry: await import(
      '../../../locales/langs/zh-CN/personnelEntry.json'
    ),
    personnelIntake: await import(
      '../../../locales/langs/zh-CN/personnelIntake.json'
    ),
  };
  return {
    $t: (key: string, values: Record<string, unknown> = {}) => {
      let found: unknown = words;
      for (const part of key.split('.'))
        found = (found as Record<string, unknown> | undefined)?.[part];
      if (typeof found !== 'string') return key;
      return found.replaceAll(/\{(\w+)\}/g, (_, name) => String(values[name]));
    },
  };
});
// 进度的中文和图形仍用原来的对照表。
vi.mock(
  '#/api',
  async () => await import('../../../api/composables/personnel-labels'),
);
// 抽屉和弹窗只留标题和内容。
vi.mock('@vben/common-ui', () => {
  const shell = () => [
    { props: ['title'], template: '<div><slot /></div>' },
    { open: vi.fn(), close: vi.fn() },
  ];
  return { useVbenDrawer: shell, useVbenModal: shell };
});
// 每个字段留一个同名输入，用来核对点缺项后的焦点。
vi.mock('./entry-fields.vue', () => ({
  default: {
    props: ['schema'],
    template:
      '<div><input v-for="x in schema" :key="x.fieldName" :id="\'entry-\' + x.fieldName" /></div>',
    methods: { flush: () => undefined, validate: () => ({ valid: true }) },
  },
}));
vi.mock('./rehire/old-staff.vue', () => ({ default: { template: '<i />' } }));
vi.mock('./rehire/profile.vue', () => ({ default: { template: '<i />' } }));
// 共用视图用真组件。
vi.mock('#/views/app/personnel/shared', async () => {
  const { default: PersonnelCompare } = await import(
    '../personnel/shared/personnel-compare.vue'
  );
  const { default: PersonnelState } = await import(
    '../personnel/shared/personnel-state.vue'
  );
  const { default: PersonnelSteps } = await import(
    '../personnel/shared/personnel-steps.vue'
  );
  const { default: PersonnelTag } = await import(
    '../personnel/shared/personnel-tag.vue'
  );
  return { PersonnelCompare, PersonnelState, PersonnelSteps, PersonnelTag };
});

const keys = ['mode', 'name', 'login', 'company', 'start', 'store', 'position'];
// 每个用例在默认的虚构发起单上改自己关心的几项。
function editor() {
  return {
    allowed: ref([...keys, 'supervisor', 'employment', 'payGroup', 'amount']),
    busy: ref(false),
    checking: ref(false),
    comparison: ref<object[]>([]),
    conflict: ref<object>(),
    dirty: ref(false),
    errors: ref<string[]>([]),
    groups: ref([]),
    login: ref(''),
    notice: ref<object>(),
    post: ref<object>(),
    posts: ref([]),
    registration: ref(''),
    rehire: ref(false),
    scopes: ref({}),
    selectedAccount: ref(false),
    state: ref('ready'),
    target: ref<object>(),
    values: ref<Record<string, unknown>>({ mode: 'SELF', seat: 'COUNT' }),
    change: vi.fn(),
    checkLogin: vi.fn(),
    prepare: vi.fn(),
    problem: (key: string) => `请补${key}`,
    read: vi.fn(),
    recheck: vi.fn(),
    refresh: vi.fn(),
    resolve: vi.fn(),
    save: vi.fn(),
    selectAccount: vi.fn(),
  };
}
const port = vi.hoisted(() => ({ form: {} as Record<string, any> }));
vi.mock('./use-issue', () => ({ useIssue: () => port.form }));

const directory = {
  companies: [{ value: '甲', label: '合成甲公司' }],
  stores: [{ value: '1', label: '合成一店', company: '甲' }],
};
// 选好岗位后接口带回的内容。
const post = {
  position: 'P',
  positionName: '合成店员',
  departmentName: '合成营业部',
  worksiteName: '合成街 1 号',
  organizationPath: '合成总部 / 合成营业部',
  limit: 5,
  used: 2,
  held: 1,
  free: 2,
  supervisor: 'M',
  chooseSupervisor: false,
  managers: [{ key: 'M', name: '合成店长' }],
};
let app: ReturnType<typeof createApp> | undefined;
let host: HTMLElement;

// 挂到页面上才能核对焦点。
function mount(props: object = {}) {
  host = document.createElement('div');
  document.body.append(host);
  app = createApp(IssueDrawer, { directory, edit: false, row: {}, ...props });
  app.component('AButton', {
    props: ['type'],
    template:
      '<button :class="{ main: type === \'primary\' }"><slot /></button>',
  });
  app.component('ACheckbox', { template: '<label><slot /></label>' });
  app.mount(host);
}

// 按文字找按钮。
function button(text: string) {
  return [...host.querySelectorAll('button')].find((item) =>
    item.textContent?.includes(text),
  );
}

beforeEach(() => {
  port.form = editor();
  // 测试环境没有滚动，只核对焦点。
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  app?.unmount();
  host.remove();
});

// 标题已经在抽屉顶上，内容里只写这张单的人和安排。
it('第一行写谁、哪个岗位、哪天到岗和进度', () => {
  port.form.values.value = {
    name: '合成新同事',
    store: '1',
    position: 'P',
    start: '2026-12-08',
  };
  port.form.post.value = post;
  mount();
  const head = host.querySelector('.issue-head');
  expect(head?.textContent).toContain('合成新同事');
  expect(head?.textContent).toContain('合成一店 · 合成店员');
  expect(head?.textContent).toContain('2026-12-08 到岗');
  expect(head?.textContent).toContain('待发起');
  expect(host.querySelector('strong')?.textContent).not.toBe('发起入职');
});

// 修改安排时姓名不在表单里，取单据上的姓名，也不再当成刚发起。
it('改用工安排时写单据上的姓名，不显示发起步骤', () => {
  port.form.values.value = { company: '甲', start: '2026-12-08' };
  mount({
    edit: true,
    row: { employeeName: '合成待岗员', progress: '待核验' },
  });
  const head = host.querySelector('.issue-head');
  expect(head?.textContent).toContain('合成待岗员');
  expect(head?.textContent).toContain('待核验');
  expect(host.textContent).not.toContain('本人补资料');
  expect(host.textContent).toContain('公司选错时');
  expect(button('确认修改')?.classList.contains('main')).toBe(true);
});

// 带出的内容逐项列名称和内容，不用再填。
it('选岗位后列出带出的部门、工作地点、组织和上级说明', () => {
  port.form.post.value = post;
  port.form.values.value.supervisor = 'M';
  mount();
  const facts = [...host.querySelectorAll('dl > div')].map((item) =>
    item.textContent?.replaceAll(/\s/g, ''),
  );
  expect(facts).toContain('部门合成营业部');
  expect(facts).toContain('工作地点合成街1号');
  expect(facts).toContain('所属组织合成总部/合成营业部');
  expect(host.textContent).toContain('上级已按岗位带出');
});

// 没有带出的项目不编造，也不写空行。
it('岗位没有返回的内容不显示', () => {
  port.form.post.value = { position: 'P', positionName: '合成店员' };
  mount();
  expect(host.querySelector('dl')).toBeNull();
  expect(host.textContent).not.toContain('上级已按岗位带出');
  expect(host.textContent).not.toContain('编制余额');
});

// 余额同时有图形和文字，没有空缺时写明后果。
it.each([
  [2, 'os-status-good', false],
  [0, 'os-status-warn', true],
])('编制还可用 %i 个', (free, kind, short) => {
  port.form.post.value = { ...post, free, used: 4 - free };
  mount();
  const state = [...host.querySelectorAll('.os-status')].find((item) =>
    item.textContent?.includes(`还可用 ${free} 个`),
  );
  expect(state?.classList.contains(kind)).toBe(true);
  expect(state?.querySelector('svg')).not.toBeNull();
  expect(host.textContent?.includes('没有空缺时不能提交审批')).toBe(short);
});

// 缺项写出名字和原因，点了光标直接进到那一项。
it('缺项摘要立即读出，点了跳到对应项', async () => {
  port.form.errors.value = ['position', 'name'];
  mount();
  const alert = host.querySelector('[role=alert]');
  expect(alert?.textContent).toContain('还有 2 项没填好');
  expect(alert?.textContent).toContain('请补position');
  const jump = [...(alert?.querySelectorAll('button') ?? [])];
  expect(jump.map((item) => item.textContent?.trim())).toEqual([
    '岗位',
    '入职员工',
  ]);
  jump[1]?.click();
  await nextTick();
  expect(document.activeElement?.id).toBe('entry-name');
});

// 账号结果分清能办和不能办，不能办的立即读出。
it.each([
  ['activate', 'os-notice-good', '确认发起时将为本人开通账号'],
  ['taken', 'os-notice-bad', '登录名已被占用'],
])('账号核对结果 %s', (login, kind, text) => {
  port.form.login.value = login;
  mount();
  const note = [...host.querySelectorAll('.os-notice')].find((item) =>
    item.textContent?.includes(text),
  );
  expect(note?.classList.contains(kind)).toBe(true);
});

// 底部只有一个主按钮，没保存的修改用图形加文字。
it('底部一个主按钮，改过没保存有提示', () => {
  port.form.dirty.value = true;
  mount();
  const bar = host.querySelector('.issue-bar');
  expect(
    [...(bar?.querySelectorAll('.main') ?? [])].map((item) =>
      item.textContent?.trim(),
    ),
  ).toEqual(['发给员工填写']);
  expect(bar?.textContent).toContain('保存草稿');
  expect(bar?.querySelector('.os-status-warn')?.textContent).toContain(
    '有内容还没保存',
  );
});

// 回执不明时只能核对，不能再发一次。
it('结果没确认时底部只留核对结果', () => {
  port.form.checking.value = true;
  mount();
  const bar = host.querySelector('.issue-bar');
  expect(bar?.querySelectorAll('button')).toHaveLength(1);
  expect(bar?.textContent).toContain('核对结果');
});

// 两人同时改时先看对照，两个去向都在，底部不留空条。
it('冲突时先看对照再选一边', () => {
  port.form.conflict.value = {};
  port.form.comparison.value = [{ label: '岗位', before: '甲', after: '乙' }];
  mount();
  expect(host.querySelector('.issue-bar')).toBeNull();
  button('使用最新内容')?.click();
  expect(port.form.resolve).toHaveBeenLastCalledWith(false);
  button('保留我的填写')?.click();
  expect(port.form.resolve).toHaveBeenLastCalledWith(true);
});

// 一项都不能填时说明原因，不留空白页。
it('没有可填项时说明找谁办理', () => {
  port.form.allowed.value = [];
  mount();
  expect(host.querySelector('.issue-bar')).toBeNull();
  expect(host.textContent).toContain('你不能填写这家门店的入职资料');
});

// 颜色只用统一变量。
it('页面里没有写死的颜色名', () => {
  port.form.post.value = { ...post, free: 0 };
  port.form.errors.value = ['name'];
  port.form.notice.value = { message: '没有保存成功', refresh: true };
  port.form.dirty.value = true;
  mount();
  expect(host.innerHTML).not.toMatch(
    /(?:red|green|amber|blue|orange)-\d|text-primary|text-destructive/,
  );
  expect(host.textContent).toContain('没有保存成功');
  expect(button('查看最新内容')).toBeDefined();
});

it('没办成时把原因滚到眼前', async () => {
  mount();
  port.form.notice.value = { message: '请联系有权限的 HR 办理。' };
  await nextTick();
  const shown = vi.mocked(Element.prototype.scrollIntoView).mock.contexts;
  expect((shown[0] as HTMLElement).textContent).toContain('请联系有权限的');
});

it('别人先改过时把对照表滚到眼前，焦点落在上面', async () => {
  mount();
  port.form.conflict.value = {};
  await nextTick();
  await nextTick();
  const card = host.querySelector('.issue-conflict');
  expect(card).not.toBeNull();
  expect(Element.prototype.scrollIntoView).toHaveBeenCalled();
  expect(document.activeElement).toBe(card);
});
