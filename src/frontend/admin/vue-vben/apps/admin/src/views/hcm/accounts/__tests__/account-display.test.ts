// 账号摘要、操作影响和管理权限的写法：先写后果，再写改前改后。
import { flushPromises, mount } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import AccountSummary from '../account-summary.vue';
import Coverage from '../admin-coverage.vue';

const service = vi.hoisted(() => ({
  change: vi.fn(),
  preview: vi.fn(),
  read: vi.fn(),
}));
vi.mock('#/api', () => ({ useHcmAdministration: () => service }));
// 带参数的词条把参数接在键名后面，方便核对填进去的内容。
vi.mock('@vben/locales', () => ({
  $t: (key: string, params: Record<string, unknown> = {}) =>
    [key, ...Object.values(params)].join(' '),
}));
const global = { components: { AButton: Button } };

/** 取出变化表的每一行，顺序是项目、现在、之后。 */
function changes(wrapper: ReturnType<typeof mount>) {
  return wrapper
    .findAll('.os-change tbody tr')
    .map((row) => row.findAll('th,td').map((cell) => cell.text()));
}

describe('账号摘要', () => {
  it.each([
    ['NORMAL', 'os-status-good'],
    ['DISABLED', 'os-status-note'],
  ])('状态 %s 有图形和文字', (status, kind) => {
    const wrapper = mount(AccountSummary, {
      global,
      props: { row: { status } },
    });
    const state = wrapper.get('.os-status');
    expect(state.classes()).toContain(kind);
    expect(state.find('svg').exists()).toBe(true);
    expect(state.text()).toBe(`hcm.account.state.${status}`);
  });

  it('没读到的分配数不写 0', () => {
    const wrapper = mount(AccountSummary, { global, props: { row: {} } });
    expect(wrapper.get('[data-account="assignments"]').text()).toBe(
      'osAccess.hcm.unread',
    );
  });
});

// 停用一个虚构账号，两项授权和一项委托会终止。
const impact = {
  action: 'DISABLE',
  assignments: '2',
  delegations: '1',
  invalidateSessions: true,
  nextPerson: 'P-0021',
  previousPerson: 'P-0021',
  realname: '示例员工',
  status: 'DISABLED',
  username: 'demo',
};
const row = { personKey: 'P-0021', status: 'NORMAL' };

describe('账号操作影响', () => {
  it.each(['DISABLE', 'UNBIND', 'REBIND'])(
    '%s 之前用提醒写清后果',
    (action) => {
      const wrapper = mount(AccountSummary, {
        global,
        props: { impact: { ...impact, action }, row },
      });
      expect(wrapper.get('.os-notice-warn').text()).toBe(
        `osAccess.hcm.accountEffect${action}`,
      );
      expect(wrapper.get('[data-action="confirm"]').text()).toBe(
        `osAccess.hcm.accountConfirm${action}`,
      );
    },
  );

  it.each(['BIND', 'ENABLE', 'CREATE'])('%s 不显示收回提醒', (action) => {
    const wrapper = mount(AccountSummary, {
      global,
      props: { impact: { ...impact, action }, row },
    });
    expect(wrapper.find('.os-notice-warn').exists()).toBe(false);
  });

  it('停用只列状态变化，人员没变不进变化表', () => {
    const wrapper = mount(AccountSummary, { global, props: { impact, row } });
    expect(changes(wrapper)).toEqual([
      [
        'hcm.account.status',
        'hcm.account.state.NORMAL',
        'hcm.account.state.DISABLED',
      ],
    ]);
    expect(wrapper.get('.os-change tfoot').text()).toBe(
      'osAccess.hcm.accountKeep',
    );
  });

  it('解除关联后人员写未关联', () => {
    const wrapper = mount(AccountSummary, {
      global,
      props: {
        impact: {
          ...impact,
          action: 'UNBIND',
          nextPerson: '',
          status: 'NORMAL',
        },
        row,
      },
    });
    expect(changes(wrapper)).toEqual([
      ['hcm.account.personKey', 'P-0021', 'hcm.account.unbound'],
    ]);
  });
});

// 当前账套的虚构管理人，到期后没有人接替。
const status = {
  actions: ['HANDOVER', 'REMOVE'],
  actorUntil: '2098-06-30T00:00:00Z',
  bookName: '示例账套',
  gapAt: '2098-06-30T00:00:00Z',
  guardVersion: '3',
  personKey: 'P-0021',
  personName: '示例员工',
  userId: 9,
  username: 'demo',
  windows: [{ from: '', until: '2098-05-01T00:00:00Z' }],
};
/** 打开管理权限卡片。 */
async function open(userId?: number) {
  const wrapper = mount(Coverage, { global, props: { userId } });
  await flushPromises();
  return wrapper;
}

describe('管理权限', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    service.read.mockResolvedValue(status);
    service.preview.mockImplementation(async (input) => ({
      ...status,
      action: input.action,
      gapAfter: '',
      gapBefore: status.gapAt,
      ticket: 'proof',
    }));
  });

  it('读取中、读取失败和没有权限分别说明', async () => {
    service.read.mockReturnValueOnce(new Promise(() => {}));
    const loading = await open(9);
    expect(loading.find('[aria-busy="true"]').exists()).toBe(true);
    service.read.mockRejectedValueOnce({ code: 503 });
    const failed = await open(9);
    expect(failed.get('.os-state-failed').attributes('role')).toBe('alert');
    await failed.get('.os-state-failed button').trigger('click');
    await flushPromises();
    expect(failed.text()).toContain('示例账套');
    service.read.mockRejectedValueOnce({ code: 403 });
    const denied = await open(9);
    expect(denied.find('.os-state-denied').exists()).toBe(true);
  });

  it('每个管理时段写清能做什么、能看谁、到什么时候', async () => {
    const wrapper = await open(9);
    const window = wrapper.get('[data-admin="window"]').text();
    expect(window).toContain('osAccess.hcm.adminCan');
    expect(window).toContain('示例账套');
    expect(window).toContain('2098-0');
    service.read.mockResolvedValueOnce({ ...status, windows: [] });
    const empty = await open(9);
    expect(empty.text()).toContain('osAccess.hcm.adminNone');
  });

  it('列表上的管理空档用留意提醒', async () => {
    service.read.mockResolvedValueOnce({ ...status, userId: 0 });
    const wrapper = await open();
    const notice = wrapper.get('.os-notice-warn').text();
    expect(notice).toContain('osAccess.hcm.adminGapNote');
    expect(notice).toContain('2098-06-');
  });

  it('撤销前列出改前改后，没有空档时明说', async () => {
    const wrapper = await open(9);
    await wrapper.get('[data-admin="REMOVE"]').trigger('click');
    expect(wrapper.get('.os-notice-warn').text()).toContain(
      'hcm.admin.helpREMOVE',
    );
    await wrapper.get('[data-admin="reason"]').setValue('岗位调整');
    await wrapper.get('[data-admin="preview"]').trigger('click');
    await flushPromises();
    const rows = changes(wrapper);
    expect(rows).toHaveLength(1);
    expect(rows[0]?.[1]).toContain('osAccess.hcm.adminTo');
    expect(rows[0]?.[2]).toBe('osAccess.hcm.adminEndNow');
    expect(wrapper.text()).toContain('osAccess.hcm.adminNoGap');
    expect(wrapper.get('[data-admin="confirm"]').text()).toBe(
      'hcm.admin.REMOVE',
    );
  });
});
