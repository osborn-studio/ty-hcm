// 办理前后的说明：读取中、现有授权、收回影响和改前改后对照。
import type { HcmAllocationImpact, HcmAllocationInput } from '#/api';

import { flushPromises, mount } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import Editor from '../scope-editor.vue';
import ScopeReview from '../scope-review.vue';

const net = vi.hoisted(() => ({ list: vi.fn(), read: vi.fn() }));
// 带参数的词条把参数接在键名后面，方便核对填进去的内容。
vi.mock('@vben/locales', () => ({
  $t: (key: string, params: Record<string, unknown> = {}) =>
    [key, ...Object.values(params)].join(' '),
}));
vi.mock('#/api', () => ({
  PaginationQuery: vi.fn(),
  useHcmAllocations: () => ({
    change: { mutateAsync: vi.fn() },
    preview: { mutateAsync: vi.fn() },
    read: { mutateAsync: net.read },
  }),
  useHcmRoles: () => ({ list: { mutateAsync: net.list } }),
}));

// 已经分配给虚构成员的一项范围。
const assigned = {
  assigned: true,
  guardVersion: '1',
  items: [
    {
      id: 'schedule',
      limit: ['s1', 's2'],
      name: '查看排班',
      objects: [
        { id: 's1', name: '一店' },
        { id: 's2', name: '二店' },
      ],
      selected: ['s1', 's2'],
      until: '2098-01-01T00:00:00Z',
      usable: true,
    },
  ],
  roleId: 3,
  roleName: 'HR 专员',
  sourceVersion: 'v1',
  until: '2098-01-01T00:00:00Z',
  userId: 21,
};
const account = {
  id: 21,
  personKey: 'P-0021',
  realname: '示例员工',
  status: 'NORMAL',
  username: 'demo',
};

/** 选择框只保留选中事件，其余控件用简单输入代替。 */
function open(props: Record<string, unknown>) {
  const input = { template: '<input />' };
  return mount(Editor, {
    global: {
      components: { AButton: Button },
      stubs: {
        'a-input': input,
        'a-select': {
          emits: ['change'],
          template: '<button data-pick @click="$emit(\'change\', 3)" />',
        },
        'a-textarea': input,
      },
    },
    props,
  });
}
/** 选好角色并等配置读回。 */
async function member() {
  const wrapper = open({ account });
  await flushPromises();
  await wrapper.get('[data-pick]').trigger('click');
  await flushPromises();
  return wrapper;
}
beforeEach(() => {
  vi.resetAllMocks();
  net.list.mockResolvedValue({ items: [] });
  net.read.mockResolvedValue(assigned);
});

describe('分配与上限编辑', () => {
  it('配置还没读回时说明正在读取', async () => {
    net.read.mockReturnValueOnce(new Promise(() => {}));
    const wrapper = open({
      role: { code: 'hr', id: 3, name: 'HR', state: 'ENABLED' },
    });
    await flushPromises();
    expect(wrapper.get('[aria-busy="true"]').text()).toContain(
      'os.state.loading',
    );
  });

  it('已分配的角色先列出现在的授权，状态带图形', async () => {
    const wrapper = await member();
    const current = wrapper.get('[data-scope-current]');
    expect(current.text()).toContain('一店、二店');
    expect(current.text()).toContain('osAccess.grant.until');
    expect(wrapper.get('.os-status').text()).toBe('hcm.scope.assigned');
    expect(wrapper.find('.os-status svg').exists()).toBe(true);
  });

  it('取消勾选时写明会收回什么', async () => {
    const wrapper = await member();
    expect(wrapper.find('[data-scope-removed]').exists()).toBe(false);
    await wrapper.get('[data-choice="schedule-s2"]').setValue(false);
    const notice = wrapper.get('[data-scope-removed]');
    expect(notice.text()).toContain('二店');
    expect(notice.text()).not.toContain('一店');
    expect(notice.text()).toContain('osAccess.hcm.scopeRemovedMember');
  });

  it('撤销前写清影响，并列出会收回的每一条', async () => {
    const wrapper = await member();
    await wrapper.get('[data-scope="revoke"]').trigger('click');
    expect(wrapper.get('.os-notice-warn').text()).toContain(
      'hcm.scope.revokeHelp',
    );
    expect(wrapper.get('[data-scope-current]').text()).toContain('查看排班');
    expect(wrapper.find('[data-choice]').exists()).toBe(false);
  });

  it('上限事项用选中状态区分，不靠主按钮颜色', async () => {
    net.read.mockResolvedValueOnce({ ...assigned, userId: 0 });
    const wrapper = open({
      role: { code: 'hr', id: 3, name: 'HR', state: 'ENABLED' },
    });
    await flushPromises();
    const choice = wrapper.get('[data-item="schedule"]');
    expect(choice.attributes('aria-pressed')).toBe('true');
    expect(wrapper.findAll('.ant-btn-primary')).toHaveLength(1);
  });
});

// 改前两条、改后一条，少了二店。
const impact = {
  after: ['查看排班 · 一店'],
  before: ['查看排班 · 一店', '查看排班 · 二店'],
  from: '',
  guardVersion: '1',
  members: '1',
  roleName: 'HR 专员',
  rules: undefined,
  tasks: '0',
  ticket: 't',
  until: '2098-01-01T00:00:00Z',
} as unknown as HcmAllocationImpact;
const input = {
  action: 'ASSIGN',
  choices: [],
  reason: '岗位调整',
  requestKey: 'k',
  roleId: 3,
  userId: 21,
} as unknown as HcmAllocationInput;

/** 挂载复核页，按需替换影响和动作。 */
function review(change = {}, action = 'ASSIGN') {
  return mount(ScopeReview, {
    global: { components: { AButton: Button } },
    props: {
      impact: { ...impact, ...change },
      input: { ...input, action },
      invalid: false,
      pending: false,
      subject: '示例员工',
    },
  });
}

describe('范围复核', () => {
  it('逐条标出会收回的范围，没变的不标', () => {
    const wrapper = review();
    const before = wrapper.findAll('[data-side="before"] li');
    expect(before[0]?.find('.os-status').exists()).toBe(false);
    expect(before[1]?.get('.os-status').text()).toBe('osAccess.hcm.scopeGone');
    expect(wrapper.get('.os-notice-warn').text()).toBe(
      'osAccess.hcm.scopeEffectASSIGN',
    );
  });

  it('只增加范围时不提示收回，新增的那条有标记', () => {
    const wrapper = review({
      after: [...(impact.before ?? []), '办理入职 · 一店'],
    });
    expect(wrapper.find('.os-notice-warn').exists()).toBe(false);
    expect(
      wrapper
        .findAll('[data-side="after"] li')
        .at(-1)
        ?.get('.os-status')
        .text(),
    ).toBe('osAccess.hcm.scopeFresh');
  });

  it('撤销时始终写明影响，按钮写动作和对象', () => {
    const wrapper = review({ after: [] }, 'REVOKE');
    expect(wrapper.get('.os-notice-warn').text()).toBe(
      'osAccess.hcm.scopeEffectREVOKE',
    );
    expect(wrapper.get('[data-scope="confirm"]').text()).toBe(
      'osAccess.hcm.scopeConfirmREVOKE',
    );
    // 整份收回时每一条都写会收回，不写成改掉。
    expect(
      wrapper
        .findAll('[data-side="before"] .os-status')
        .map((item) => item.text()),
    ).toEqual(['osAccess.hcm.scopeTaken', 'osAccess.hcm.scopeTaken']);
  });

  it('读不到的数量写没有读到，零照常显示', () => {
    const facts = review()
      .findAll('dl > div')
      .map((row) => [row.get('dt').text(), row.get('dd').text()]);
    expect(facts).toContainEqual(['hcm.scope.rules', 'osAccess.hcm.unread']);
    expect(facts).toContainEqual(['hcm.scope.tasks', '0']);
  });
});
