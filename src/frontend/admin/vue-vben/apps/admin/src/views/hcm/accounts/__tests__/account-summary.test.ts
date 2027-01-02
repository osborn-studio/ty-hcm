// 独立验证账号详情与操作影响复核，组件不依赖请求层或后端数据。
import { mount } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { describe, expect, it, vi } from 'vitest';

import AccountSummary from '../account-summary.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 完整详情使用合成账号与超出安全整数范围的人员稳定键。
const detailRow = {
  boundAt: '2026-12-17T08:00:00+08:00',
  endAt: '2027-12-31T23:59:59+08:00',
  personKey: '9007199254740993',
  realname: '合成姓名',
  roles: ['合成角色甲', '合成角色乙'],
  startAt: '2026-12-17T00:00:00+08:00',
  status: 'NORMAL',
  username: 'synthetic-account',
};

/** 挂载只读详情，使用项目已有的真实 Ant Design 按钮。 */
function mountSummary(props: Record<string, unknown> = {}) {
  return mount(AccountSummary, {
    global: { components: { AButton: Button } },
    props,
  });
}

describe('账号当前详情', () => {
  // 当前及预约分配数并非本次将终止的分配数，必须独立显示并避免数字转换。
  it.each(['0', '9007199254740995'])('展示详情中的分配数 %s', (assignments) => {
    const view = mountSummary({ row: { ...detailRow, assignments } });

    expect(view.text()).toContain('hcm.account.currentAssignments');
    expect(view.get('[data-account="assignments"]').text()).toBe(assignments);
    expect(view.text()).not.toContain('hcm.account.assignments');
  });

  // 当前详情完整展示稳定键与角色，时间写本地时刻并保留原文，且不进入复核模式。
  it('展示全部字段并保留稳定键和 ISO 时间原文', () => {
    const view = mountSummary({ row: detailRow });

    expect(view.text()).toContain('hcm.account.username');
    expect(view.text()).toContain(detailRow.username);
    expect(view.text()).toContain('hcm.account.realname');
    expect(view.text()).toContain(detailRow.realname);
    expect(view.text()).toContain('hcm.account.state.NORMAL');
    expect(view.text()).toContain(detailRow.personKey);
    expect(view.text()).toContain(detailRow.roles[0]);
    expect(view.text()).toContain(detailRow.roles[1]);
    expect(
      view.findAll('time').map((time) => time.attributes('datetime')),
    ).toEqual([detailRow.startAt, detailRow.endAt, detailRow.boundAt]);
    expect(view.find('[data-action="confirm"]').exists()).toBe(false);
  });

  // 未绑定、无截止和无角色都有明确提示，缺失普通字段写没有记录。
  it('空详情给出明确提示且不显示复核按钮', () => {
    const view = mountSummary({ row: { roles: [] } });

    expect(view.text()).toContain('hcm.account.unbound');
    expect(view.text()).toContain('hcm.account.unlimited');
    expect(view.text()).toContain('hcm.account.noRoles');
    expect(view.text()).toContain('os.none');
    expect(view.find('[data-action="cancel"]').exists()).toBe(false);
    expect(view.find('[data-action="back"]').exists()).toBe(false);
    expect(view.find('[data-action="confirm"]').exists()).toBe(false);
  });
});

// 完整换绑影响使用十进制字符串计数，覆盖安全整数边界之外的值。
const reviewImpact = {
  action: 'REBIND',
  assignments: '9007199254740993',
  delegations: '0',
  invalidateSessions: true,
  nextName: '合成新姓名',
  nextPerson: 'person-9007199254740994',
  previousPerson: 'person-9007199254740993',
  realname: '合成账号姓名',
  status: 'NORMAL',
  username: 'review-account',
};

describe('账号操作影响复核', () => {
  // 复核页完整展示动作、身份变化、终止数量、会话提醒与操作原因。
  it('展示换绑影响并保留大整数计数字符串', () => {
    const view = mountSummary({
      impact: reviewImpact,
      reason: '合成换绑原因',
    });

    expect(view.text()).toContain('hcm.account.review');
    expect(view.text()).toContain('hcm.account.action.REBIND');
    expect(view.text()).toContain(reviewImpact.username);
    expect(view.text()).toContain(reviewImpact.realname);
    expect(view.text()).toContain('hcm.account.state.NORMAL');
    // 原人员和新人员放在同一行的「现在」「之后」两列。
    const person = view.get('.os-change tbody tr');
    expect(person.get('th').text()).toBe('hcm.account.personKey');
    expect(person.findAll('td')[0]?.text()).toBe(reviewImpact.previousPerson);
    expect(person.findAll('td')[1]?.text()).toContain(reviewImpact.nextPerson);
    expect(person.findAll('td')[1]?.text()).toContain(reviewImpact.nextName);
    expect(view.text()).toContain('hcm.account.assignments');
    expect(view.text()).toContain(reviewImpact.assignments);
    expect(view.text()).toContain('hcm.account.delegations');
    expect(view.text()).toContain(reviewImpact.delegations);
    expect(view.text()).toContain('hcm.account.invalidateSessions');
    expect(view.text()).toContain('hcm.account.reason');
    expect(view.text()).toContain('合成换绑原因');
    expect(view.text()).not.toContain('hcm.account.enableNotice');
    expect(view.text()).not.toContain('hcm.account.createNotice');
  });

  // 六种动作都使用固定大写翻译键，启用和开户分别展示专属提示。
  it.each(['CREATE', 'BIND', 'UNBIND', 'REBIND', 'DISABLE', 'ENABLE'])(
    '按 %s 动作显示复核内容',
    (action) => {
      const view = mountSummary({
        impact: { ...reviewImpact, action },
        reason: '合成操作原因',
      });

      expect(view.text()).toContain(`hcm.account.action.${action}`);
      expect(view.text().includes('hcm.account.enableNotice')).toBe(
        action === 'ENABLE',
      );
      expect(view.text().includes('hcm.account.createNotice')).toBe(
        action === 'CREATE',
      );
    },
  );

  // 无会话失效要求时不显示提醒，避免把其他动作误解为强制退出。
  it('会话不失效时隐藏提醒', () => {
    const view = mountSummary({
      impact: { ...reviewImpact, invalidateSessions: false },
      reason: '合成操作原因',
    });

    expect(view.text()).not.toContain('hcm.account.invalidateSessions');
  });

  // 三个按钮仅回传无参事件；等待时全部禁用且点击不增加事件。
  it('回传无参事件并在等待期间禁用全部按钮', async () => {
    const view = mountSummary({
      impact: reviewImpact,
      pending: false,
      reason: '合成操作原因',
    });

    await view.get('[data-action="cancel"]').trigger('click');
    await view.get('[data-action="back"]').trigger('click');
    await view.get('[data-action="confirm"]').trigger('click');
    expect(view.emitted('cancel')).toEqual([[]]);
    expect(view.emitted('back')).toEqual([[]]);
    expect(view.emitted('confirm')).toEqual([[]]);

    await view.setProps({ pending: true });
    for (const action of ['cancel', 'back', 'confirm']) {
      const button = view.get(`[data-action="${action}"]`);
      expect((button.element as HTMLButtonElement).disabled).toBe(true);
      await button.trigger('click');
    }
    expect(view.emitted('cancel')).toHaveLength(1);
    expect(view.emitted('back')).toHaveLength(1);
    expect(view.emitted('confirm')).toHaveLength(1);
  });

  // 外部标记无效时只禁用确认，仍允许取消和返回编辑。
  it('无效复核禁用确认但保留取消与返回', async () => {
    const view = mountSummary({
      impact: reviewImpact,
      invalid: true,
      reason: '合成操作原因',
    });

    expect(view.text()).toContain('hcm.account.invalidImpact');
    expect(
      (view.get('[data-action="confirm"]').element as HTMLButtonElement)
        .disabled,
    ).toBe(true);
    expect(
      (view.get('[data-action="cancel"]').element as HTMLButtonElement)
        .disabled,
    ).toBe(false);
    expect(
      (view.get('[data-action="back"]').element as HTMLButtonElement).disabled,
    ).toBe(false);
    await view.get('[data-action="confirm"]').trigger('click');
    expect(view.emitted('confirm')).toBeUndefined();
  });

  // 缺失、负数、小数、科学计数法、空白和非数字均不是合法十进制计数。
  it.each([undefined, '', '-1', '1.5', '1e3', ' 1', 'NaN'])(
    '拒绝非法分配计数 %s',
    (assignments) => {
      const view = mountSummary({
        impact: { ...reviewImpact, assignments },
        reason: '合成操作原因',
      });

      expect(view.text()).toContain('hcm.account.invalidImpact');
      expect(
        (view.get('[data-action="confirm"]').element as HTMLButtonElement)
          .disabled,
      ).toBe(true);
      if (assignments) expect(view.text()).not.toContain(assignments);
    },
  );

  // 委托计数与分配计数采用相同校验，不能用浮点转换掩盖非法输入。
  it('拒绝非法委托计数', () => {
    const view = mountSummary({
      impact: { ...reviewImpact, delegations: '2.5' },
      reason: '合成操作原因',
    });

    expect(view.text()).toContain('hcm.account.invalidImpact');
    expect(view.text()).not.toContain('2.5');
    expect(
      (view.get('[data-action="confirm"]').element as HTMLButtonElement)
        .disabled,
    ).toBe(true);
  });

  // 即使调用方误传额外字段，复核页也不得展示票据、凭据和核准依据。
  it('不展示票据凭据与核准依据', () => {
    const sensitiveValues = [
      'synthetic-ticket-value',
      'synthetic-credential-value',
      'synthetic-approval-basis',
    ];
    const view = mountSummary({
      impact: {
        ...reviewImpact,
        approvalBasis: sensitiveValues[2],
        credential: sensitiveValues[1],
        ticket: sensitiveValues[0],
      },
      reason: '合成操作原因',
    });

    for (const value of sensitiveValues) {
      expect(view.text()).not.toContain(value);
    }
  });
});

// 保留管理权的提示只依据服务端复核。
it('核实首绑后明确保留管理权和再次登录', () => {
  const impact = { ...reviewImpact, action: 'BIND', preservesAdmin: true };
  const w = mountSummary({ impact });
  expect(w.text()).toContain('hcm.admin.preserved');
  expect(w.text()).toContain('hcm.account.invalidateSessions');
});
