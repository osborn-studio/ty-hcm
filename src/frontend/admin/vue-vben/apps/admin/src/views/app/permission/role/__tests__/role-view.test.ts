// 角色几处界面写给人看的内容：能做什么、能看谁、到什么时候，收回之前先写影响，没读到不写 0。
import type { RoleTemplate } from '#/api/composables/enterprise-roles';

import { flushPromises, mount } from '@vue/test-utils';
import { Checkbox } from 'ant-design-vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import DefinitionEditor from '../definition-editor.vue';
import RoleDrawer from '../role-drawer.vue';
import RoleMembers from '../role-members.vue';
import RoleReview from '../role-review.vue';
import RoleWorkspace from '../role-workspace.vue';
import RuleChanges from '../rule-changes.vue';
import RuleText from '../rule-text.vue';

const service = vi.hoisted(() => ({
  ApplyDefinition: vi.fn(),
  ApplyTemplate: vi.fn(),
  PreviewDefinition: vi.fn(),
  PreviewTemplate: vi.fn(),
  ReadTemplate: vi.fn(),
  listDirectory: vi.fn(),
  saveDirectory: vi.fn(),
}));
// 词条替身带上参数，能看到数量和名称有没有写出来。
const say = vi.hoisted(
  () => (key: string, args?: Record<string, unknown>) =>
    args ? `${key} ${Object.values(args).join(' ')}` : key,
);
vi.mock('@vben/locales', () => ({
  $t: say,
  useI18n: () => ({ t: say }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({ accessCodes: [] }),
}));
vi.mock('#/stores/authentication.store', () => ({ useAuthStore: () => ({}) }));
vi.mock('#/api/composables/directory', () => service);
vi.mock('#/api/composables/enterprise-users', () => ({ enterpriseUsers: {} }));
vi.mock('#/api/composables/enterprise-roles', () => ({
  enterpriseRoles: service,
}));
vi.mock('../../../opm/user/list/user-business.vue', () => ({
  default: { template: '<div></div>' },
}));
vi.mock('../steward-panel.vue', () => ({
  default: { template: '<div></div>' },
}));

// 两个事项、两家店的虚构目录。页面只用到名称，其余字段不写。
const catalogs = [
  {
    bookId: '5',
    items: [
      {
        id: 'schedule',
        name: '查看排班',
        objects: [
          { id: '1', name: '一店' },
          { id: '2', name: '二店' },
        ],
      },
      { id: 'leave', name: '批准请假', objects: [{ id: '1', name: '一店' }] },
    ],
    sourceVersion: '1',
  },
] as unknown as RoleTemplate['catalogs'];
const target = {
  catalogs,
  copyable: [],
  current: [],
  defaultVersion: '',
  defaults: [],
  history: [],
  revision: 'verified',
  role: {
    code: 'store',
    description: '',
    id: 7,
    kind: 'CUSTOM',
    name: '店长',
    state: 'ENABLED',
    version: '2',
  },
};
// 一条规则。没写的部分用同一套默认值。
const rule = (itemId = 'schedule', objectIds = ['1', '2']) => ({
  bookId: '5',
  itemId,
  objectIds,
  sourceVersion: '1',
  until: '2099-05-01T00:00:00Z',
});
const global = {
  stubs: {
    ADrawer: { template: '<div><slot /><slot name="footer" /></div>' },
  },
};

beforeEach(() => vi.resetAllMocks());

describe('角色权限的写法', () => {
  it('每条权限先写能做什么、能看谁、到什么时候', () => {
    const view = mount(RuleText, { props: { rule: rule(), target } });
    const labels = view.findAll('.grant-facts dt').map((row) => row.text());
    expect(labels).toEqual([
      'osAccess.grant.can',
      'osAccess.grant.who',
      'osAccess.grant.until',
    ]);
    expect(view.get('.grant-facts').text()).toContain('一店、二店');
  });

  it('没有范围和期限时写没有记录，不写横线', () => {
    const bare = { ...rule('schedule', []), until: undefined };
    const view = mount(RuleText, { props: { rule: bare, target } });
    expect(view.text()).not.toContain('—');
    expect(view.get('.grant-facts').text()).toContain('os.none');
  });
});

describe('收回之前的说明', () => {
  it('撤掉整项或少了范围都列出来，并写明成员也会一起收回', () => {
    const changes = [
      { action: 'removed', before: rule('leave', ['1']) },
      { action: 'changed', after: rule('schedule', ['1']), before: rule() },
    ];
    const view = mount(RuleChanges, { props: { changes, target } });
    const notice = view.get('[data-testid="rule-revoked"]').text();
    expect(notice).toContain('批准请假');
    expect(notice).toContain('二店');
    expect(notice).toContain('osAccess.role.takenEffect');
    // 改前改后逐项对照，没变的期限不重复列。
    expect(view.findAll('table')[1]?.text()).not.toContain(
      'osAccess.grant.until',
    );
  });

  it('只新增时不写收回', () => {
    const changes = [{ action: 'added', after: rule() }];
    const view = mount(RuleChanges, { props: { changes, target } });
    expect(view.find('[data-testid="rule-revoked"]').exists()).toBe(false);
    expect(view.text()).toContain('osAccess.role.nothing');
  });

  it('影响数量没有读到时写明，不写 0 也不写横线', () => {
    const view = mount(RoleReview, {
      props: {
        busy: false,
        impact: { members: '3', rules: undefined, tasks: '0' } as never,
        issue: '',
      },
    });
    const text = view.get('[data-testid="role-impact"]').text();
    expect(text).toContain('osAccess.role.unread');
    expect(text).not.toContain('—');
  });

  it('停用前写清状态从什么变成什么，按钮写动作和对象', async () => {
    const row = target.role;
    service.PreviewDefinition.mockResolvedValue({
      guardVersion: '8',
      members: '2',
      row: { ...row, state: 'DISABLED' },
      rules: '0',
      tasks: '0',
    });
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    const view = mount(DefinitionEditor, {
      attachTo: document.body,
      props: { action: 'DISABLE', row },
    });
    await view.get('[data-testid="role-reason"]').setValue('门店合并');
    await view.get('[data-testid="role-preview"]').trigger('click');
    await flushPromises();
    // 焦点落到核对内容开头，先看到影响再看到按钮。
    expect(document.activeElement).toBe(
      view.get('[data-testid="role-impact"]').element,
    );
    expect(scroll).toHaveBeenCalledWith({ block: 'start' });
    expect(view.get('table').text()).toContain('hcm.state.ENABLED');
    expect(view.get('table').text()).toContain('hcm.state.DISABLED');
    expect(view.get('[data-testid="role-confirm"]').text()).toBe(
      'osAccess.role.do.DISABLE',
    );
    view.unmount();
  });
});

describe('角色详情', () => {
  // 用同一份模板打开详情，可以补几项。
  async function open(extra = {}) {
    service.ReadTemplate.mockResolvedValue({
      ...target,
      current: [rule()],
      ...extra,
    });
    const props = { row: target.role, showMembers: true, writable: true };
    const view = mount(RoleWorkspace, { global, props });
    await flushPromises();
    return view;
  }

  it('状态不靠颜色，说明缺失时写没有记录', async () => {
    const view = await open();
    expect(view.find('.ant-tag').exists()).toBe(false);
    expect(view.get('.os-status').text()).toBe('ENABLED');
    expect(view.text()).not.toContain('—');
    expect(view.text()).toContain('osAccess.role.union');
  });

  it('修订记录用时间线，写出谁也能看懂的动作、原因和当时的权限', async () => {
    const history = [
      {
        action: 'EDIT',
        at: '2026-12-01T12:00:00Z',
        reason: '调整门店',
        rules: [rule()],
        version: '3',
      },
    ];
    const view = await open({ history });
    const line = view.get('[data-testid="role-history"]');
    expect(line.element.tagName).toBe('OL');
    expect(line.text()).toContain('调整门店');
    expect(line.text()).toContain('2026-12-01');
    // 收起时里面不留可聚焦的内容，否则 Tab 会跑出抽屉。
    expect(line.findAll('summary')).toHaveLength(1);
    const fold = line.get('details');
    (fold.element as HTMLDetailsElement).open = true;
    await fold.trigger('toggle');
    expect(line.text()).toContain('一店、二店');
  });

  it('没读到业务权限时可以当场重新读取', async () => {
    service.ReadTemplate.mockRejectedValueOnce({ code: 503 });
    service.ReadTemplate.mockResolvedValueOnce({ ...target, current: [] });
    const props = { row: target.role, writable: true };
    const view = mount(RoleWorkspace, { global, props });
    await flushPromises();
    await view.get('[data-testid="template-retry"]').trigger('click');
    await flushPromises();
    expect(view.find('[data-testid="template-error"]').exists()).toBe(false);
    expect(service.ReadTemplate).toHaveBeenCalledTimes(2);
  });
});

describe('角色成员', () => {
  const role = {
    code: 'store',
    id: 7,
    memberIds: [5],
    name: '店长',
    status: 'ON',
    version: '9',
  };
  const user = {
    id: 5,
    realname: '李四',
    roleIds: [7, 8, 9],
    status: 'NORMAL',
    username: 'lead',
    version: '3',
  };

  it('用清单列出，写明这个人还有几个角色，移出前先写影响', async () => {
    service.listDirectory.mockImplementation(async (kind: string) => ({
      items: kind === 'user' ? [user] : [role],
    }));
    const access = { actor: 3, readable: true, writable: true };
    const view = mount(RoleMembers, { global, props: { access, role } });
    await flushPromises();
    const item = view.get('ul li');
    expect(item.text()).toContain('李四');
    expect(item.text()).toContain('osAccess.role.others 2');
    view.getComponent(Checkbox).vm.$emit('change');
    await flushPromises();
    const review = view.get('[data-testid="member-review"]').text();
    expect(review).toContain('李四');
    expect(review).toContain('osAccess.role.leaveEffect');
    view.unmount();
  });
});

it('目录权限取消勾选后，保存前列出会收回哪些', async () => {
  const permission = [
    { code: 'directory:user:read', id: 1, name: '查看用户', status: 'ON' },
    { code: 'directory:org:read', id: 2, name: '查看组织', status: 'ON' },
  ];
  const view = mount(
    {
      components: { RoleDrawer },
      data: () => ({
        model: {
          id: 7,
          memberIds: [5, 6],
          name: '店长',
          permissionIds: [1, 2],
        },
        options: { permission },
      }),
      template:
        '<RoleDrawer v-model="model" :options="options" permissions-only />',
    },
    {},
  );
  expect(view.find('[data-testid="permission-revoked"]').exists()).toBe(false);
  await view.setData({ model: { permissionIds: [1] } });
  const notice = view.get('[data-testid="permission-revoked"]').text();
  expect(notice).toContain('查看组织');
  expect(notice).not.toContain('查看用户');
});
