// 01-03 成员指定期限的编辑与本次预览走应用的真实语言装载（PRD v0.2 第 92、97、99 行）：
// 标明申请截止与确认后生效，异常核对分支用已批准的待核对提示，都不露翻译键；
// 时刻、请求与直授编辑的用词不受影响。
import { createApp } from 'vue';

import { i18n, loadLocaleMessages } from '@vben/locales';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';

import { setupI18n } from '../../../../../../locales';
import enUS from '../../../../../../locales/langs/en-US/hcm.json';
import zhCN from '../../../../../../locales/langs/zh-CN/hcm.json';
import { messages as directMessages } from '../../../../access/messages';
import UserBusiness from '../user-business.vue';

// 接口替身只替换数据来源，语言装载保持真实。
const api = vi.hoisted(() => ({
  ApplyEditor: vi.fn(),
  GetAllocation: vi.fn(),
  PreviewEditor: vi.fn(),
  ReadEditor: vi.fn(),
}));
vi.mock('#/api/composables/hcm-allocations', () => ({
  readHcmAllocations: (args: unknown) => api.GetAllocation(args),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseUsers: api } }));
vi.mock('#/stores/password', () => ({ encryptPassword: () => 'cipher' }));
vi.mock('#/api/composables/hcm-accounts', () => ({
  listHcmAccountPeople: async () => ({ items: [], total: '0' }),
}));

// 不替换 @vben/locales：核心语言包合并本应用 langs 下的 hcm.json，缺键时原样显示键名。
beforeAll(async () => {
  await setupI18n(createApp({ render: () => null }));
});
beforeEach(() => vi.resetAllMocks());
afterEach(() => vi.clearAllMocks());

// 本人独立登录的合成账号与入口角色。
const row = {
  id: 5,
  username: 'lead',
  realname: '李四',
  status: 'NORMAL',
  version: '73',
};
const role = { id: 13, code: 'hcm:hr', status: 'ON', name: 'HR 专员' };
const context = { bookId: '1', timeZone: 'Asia/Shanghai', evaluatedAt: '' };
const snapshot = {
  account: { ...row, personKey: 'EMP', version: '3' },
  context,
  guardVersion: '9',
};
// 上海账套的一店核准至 2099 年，申请截止填 2098-01-01 10:00。
const ceiling = {
  context,
  guardVersion: '9',
  items: [
    {
      id: 'read',
      limit: ['one'],
      name: '排班查看',
      objects: [{ id: 'one', name: '一店' }],
      until: '2099-05-01T00:00:00Z',
      usable: true,
    },
  ],
  roleId: 13,
  sourceVersion: 'b',
  userId: 5,
};
// 即时授权的结构化预览：起点省略，截止即上面填写的那一刻。
const review = {
  action: 'ASSIGN',
  afterCount: 1,
  // 勾选的一店，确认后即时生效。
  afterRows: [
    {
      dateFrom: '2098-01-01',
      dateTo: '2098-01-01',
      immediate: true,
      itemId: 'read',
      itemName: '排班查看',
      objectId: 'one',
      objectName: '一店',
      until: '2098-01-01T02:00:00Z',
    },
  ],
  beforeCount: 0,
  context,
  roleId: 13,
  sourceVersion: 'b',
};
const impact = {
  allocations: [
    {
      members: '1',
      review,
      roleName: 'HR 专员',
      rules: '0',
      tasks: '0',
      until: '2098-01-01T02:00:00Z',
    },
  ],
  guardVersion: '9',
};

function open() {
  return mount(UserBusiness, {
    global: { plugins: [i18n] },
    props: { canAssign: true, focusRole: role, roles: [role], row },
  });
}
// 挂载后的用户办理抽屉，带 prepare 等对外方法。
type Page = ReturnType<typeof open>;

// 角色成员入口：挂载后自动读取一次上限并生成指定期限草稿。
async function editor() {
  api.ReadEditor.mockResolvedValue(snapshot);
  api.GetAllocation.mockResolvedValue(ceiling);
  api.PreviewEditor.mockResolvedValue(impact);
  const page = open();
  await flushPromises();
  return page;
}

// 截止输入所在单元的首行说明即其标签。
function endCaption(page: Page) {
  return (
    page
      .get('[data-testid="user-scope-until"]')
      .element.previousElementSibling?.querySelector('span')
      ?.textContent?.trim() ?? ''
  );
}

// 勾选唯一门店、填截止与原因后预览，与既有规格走同一份请求。
async function preview(page: Page) {
  await page
    .get('input[data-object="one"],[data-object="one"] input')
    .setValue(true);
  await page
    .get('[data-testid="user-scope-until"]')
    .setValue('2098-01-01T10:00');
  await page.get('[data-testid="user-reason"]').setValue('排班');
  await page.vm.prepare();
  await flushPromises();
}

// 本次预览按段落逐行核对，不依赖整块文本拼接。
function impactLines(page: Page) {
  return page
    .get('[data-testid="user-impact"]')
    .findAll('p')
    .map((line) => line.text());
}

// 翻译键的原样形态，业务文字里不得出现。
const bareKey = /hcm\.[a-z]+\.[A-Za-z]+/u;

it('成员指定期限的编辑标明申请截止（不含）与账套时区', async () => {
  const page = await editor();
  expect(endCaption(page)).toBe('申请截止（不含） * · 北京时间');
  expect(page.text()).not.toMatch(bareKey);
  page.unmount();
});

it('本次预览用业务文字标明申请截止与确认后生效，时刻仍按账套时区显示', async () => {
  const page = await editor();
  await preview(page);
  const lines = impactLines(page);
  expect(lines).toContain('申请截止（不含） · 2098-01-01 10:00:00（北京时间）');
  expect(lines).toContain('确认后生效 – 2098-01-01 10:00:00（北京时间）');
  expect(page.text()).not.toMatch(bareKey);
  page.unmount();
});

// 标签只动文案：预览请求仍是账套输入换算的同一瞬时。
it('标签改动不触碰申请时刻与预览请求', async () => {
  const page = await editor();
  await preview(page);
  expect(api.PreviewEditor).toHaveBeenCalledWith(
    expect.objectContaining({
      allocations: [
        expect.objectContaining({
          action: 'ASSIGN',
          until: '2098-01-01T02:00:00.000Z',
        }),
      ],
    }),
  );
  page.unmount();
});

it('英文同样标明申请截止与确认后生效，并保留不含端点', async () => {
  await loadLocaleMessages('en-US');
  const page = await editor();
  expect(endCaption(page)).toBe('Requested end (exclusive) * · 北京时间');
  await preview(page);
  const lines = impactLines(page);
  expect(lines).toContain(
    'Requested end (exclusive) · 2098-01-01 10:00:00（北京时间）',
  );
  expect(lines).toContain(
    'Effective after confirmation – 2098-01-01 10:00:00（北京时间）',
  );
  expect(page.text()).not.toMatch(bareKey);
  page.unmount();
  await loadLocaleMessages('zh-CN');
});

// 同一含义在成员指定期限与个人直授编辑中用词一致，直授的既有语义不变。
it('成员指定期限与直授编辑的申请截止用词一致', () => {
  expect(zhCN.scope.requestUntil).toBe(directMessages['zh-CN'].until);
  expect(enUS.scope.requestUntil).toBe(directMessages['en-US'].until);
  expect(directMessages['zh-CN'].until).toBe('申请截止（不含）');
  expect(directMessages['en-US'].until).toBe('Requested end (exclusive)');
});

// 异常核对：服务端核对与封存请求不同源，预览被阻断，明细不展示。
async function blocked() {
  const page = await editor();
  const scope = impact.allocations[0];
  api.PreviewEditor.mockResolvedValue({
    allocations: [{ ...scope, review: { ...review, sourceVersion: 'other' } }],
    guardVersion: '9',
  });
  await preview(page);
  return page;
}

// 只留含指定词或形如翻译键的预览行，用来整行核对提示文字。
function notableLines(page: Page, word: string) {
  return impactLines(page).filter(
    (line) => line.includes(word) || bareKey.test(line),
  );
}

it('成员预览的异常核对分支以已批准的待核对提示代替明细，不露翻译键', async () => {
  const page = await blocked();
  expect(notableLines(page, '核对')).toEqual(['资料待核对']);
  expect(page.get('[data-testid="user-issue"]').text()).toContain(
    '预览结果与申请不一致，不能确认。',
  );
  expect(page.text()).not.toMatch(bareKey);
  page.unmount();
});

it('异常核对的英文同为待核对提示，不露翻译键', async () => {
  await loadLocaleMessages('en-US');
  const page = await blocked();
  expect(notableLines(page, 'verification')).toEqual([
    'Details need verification',
  ]);
  expect(page.text()).not.toMatch(bareKey);
  page.unmount();
  await loadLocaleMessages('zh-CN');
});
