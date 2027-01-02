// 独立验证范围复核界面，不依赖请求层、后端服务或语言包。
import type { HcmAllocationImpact, HcmAllocationInput } from '#/api';

import { mount, type VueWrapper } from '@vue/test-utils';
import { Button } from 'ant-design-vue';
import { describe, expect, it, vi } from 'vitest';

import ScopeReview from '../scope-review.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 完整输入使用合成标识，内部键只用于验证不会泄露到界面。
const baseInput: HcmAllocationInput = {
  action: 'ASSIGN',
  choices: [
    {
      dateFrom: '2027-01-01',
      dateTo: '2027-12-31',
      itemId: 'internal-item-id',
      objectIds: ['internal-object-id'],
    },
    {
      dateFrom: '',
      dateTo: '',
      itemId: 'internal-second-item-id',
      objectIds: [],
    },
  ],
  from: '2026-12-20T09:00:00+08:00',
  guardVersion: '7',
  reason: '合成调店复核',
  requestKey: 'internal-request-key',
  roleId: 42,
  sourceVersion: 'internal-source-version',
  until: '2027-12-31T23:59:59+08:00',
  userId: 43,
};

// 影响计数保留十进制字符串，覆盖超出安全整数范围的值。
const baseImpact: HcmAllocationImpact = {
  review: undefined,
  after: ['门店数据 · 新门店 [STORE/new-store]'],
  before: ['门店数据 · 原门店 [STORE/old-store]'],
  from: baseInput.from,
  guardVersion: '7',
  members: '9007199254740993',
  roleName: '合成店长角色',
  rules: '3',
  tasks: '2',
  ticket: 'internal-ticket-value',
  until: baseInput.until,
};

/** 挂载真实全局按钮，并允许各用例替换完整属性。 */
function mountReview(props: Record<string, unknown> = {}) {
  return mount(ScopeReview, {
    global: { components: { AButton: Button } },
    props: {
      impact: baseImpact,
      input: baseInput,
      invalid: false,
      pending: false,
      subject: '合成成员姓名',
      ...props,
    },
  });
}

/** 读取真实按钮的禁用状态。 */
function isDisabled(view: VueWrapper, action: string): boolean {
  return (view.get(`[data-scope="${action}"]`).element as HTMLButtonElement)
    .disabled;
}

describe('范围差异与影响复核', () => {
  // 复核页展示完整业务信息，但不出现内部票据、请求号、目录版本及对象键。
  it('展示前后范围、业务字段和业务日期并隐藏内部键', () => {
    const view = mountReview();
    const text = view.text();

    expect(text).toContain('hcm.scope.review');
    expect(text).toContain('hcm.scope.role');
    expect(text).toContain(baseImpact.roleName);
    expect(text).toContain('hcm.scope.member');
    expect(text).toContain('合成成员姓名');
    expect(text).toContain('hcm.scope.ASSIGN');
    expect(text).toContain(baseImpact.members);
    expect(text).toContain('hcm.scope.members');
    expect(text).toContain('hcm.scope.rules');
    expect(text).toContain('hcm.scope.tasks');
    expect(text).toContain('hcm.scope.reason');
    expect(text).toContain(baseInput.reason);
    expect(text).toContain('hcm.scope.before');
    expect(text).toContain(baseImpact.before?.[0]);
    expect(text).toContain('hcm.scope.after');
    expect(text).toContain(baseImpact.after?.[0]);
    expect(text).toContain('hcm.scope.start');
    expect(text).toContain('hcm.scope.end');
    // 界面写本地时间和时区，原始时刻留在标签里。
    expect(
      view.findAll('time').map((time) => time.attributes('datetime')),
    ).toEqual([baseImpact.from, baseImpact.until]);
    expect(view.findAll('[data-scope-date]')).toHaveLength(1);
    expect(text).toContain('hcm.scope.dates');
    expect(text).toContain('2027-01-01');
    expect(text).toContain('2027-12-31');

    const internalValues = [
      'internal-ticket-value',
      'internal-request-key',
      'internal-source-version',
      'internal-item-id',
      'internal-second-item-id',
      'internal-object-id',
    ];
    for (const value of internalValues) expect(text).not.toContain(value);
    expect(view.find('input, textarea, select').exists()).toBe(false);
  });

  // 三种动作只使用主控约定的翻译键。
  it.each(['LIMIT', 'ASSIGN', 'REVOKE'])('展示 %s 目标动作', (action) => {
    const view = mountReview({
      input: {
        ...baseInput,
        action,
        choices: action === 'REVOKE' ? [] : baseInput.choices,
        userId: action === 'LIMIT' ? 0 : baseInput.userId,
      },
    });

    expect(view.text()).toContain(`hcm.scope.${action}`);
  });

  // 空范围分别解释原范围和新范围，明确空集合不会产生数据权。
  it('前后范围均为空时分别显示无数据范围解释', () => {
    const view = mountReview({
      impact: { ...baseImpact, after: [], before: [] },
      input: { ...baseInput, choices: [] },
    });

    expect(view.findAll('[data-scope-empty]')).toHaveLength(2);
    expect(view.text()).toContain('hcm.scope.none');
    expect(view.find('[data-scope-date]').exists()).toBe(false);
    expect(view.text()).not.toContain('hcm.scope.dates');
  });

  // 成员名称为空或纯空白时整行隐藏，立即生效使用指定翻译键。
  it.each(['', '   '])('隐藏空成员名称并显示确认时生效', (subject) => {
    const view = mountReview({
      impact: { ...baseImpact, from: '' },
      input: { ...baseInput, from: '' },
      subject,
    });

    // 「涉及成员」的键名含有「成员」的键名，所以按项目名逐个比较。
    const labels = view.findAll('dt').map((item) => item.text());
    expect(labels).not.toContain('hcm.scope.member');
    expect(labels).toContain('hcm.scope.members');
    expect(view.text()).toContain('hcm.scope.now');
  });

  // 没有显式业务日期时不显示日期区，撤销没有期限时写没有记录。
  it('无业务日期与撤销期限时不制造日期内容', () => {
    const view = mountReview({
      impact: { ...baseImpact, after: [], from: '', until: '' },
      input: {
        ...baseInput,
        action: 'REVOKE',
        choices: [],
        from: '',
        until: '',
      },
    });

    expect(view.find('[data-scope-date]').exists()).toBe(false);
    expect(view.text()).not.toContain('hcm.scope.dates');
    expect(view.text()).toContain('hcm.scope.start');
    expect(view.text()).toContain('hcm.scope.end');
    expect(view.text()).toContain('os.none');
  });
});

describe('复核事件与确认门禁', () => {
  // 三个按钮只发送无参事件，取消和返回不会间接触发确认。
  it('发送三个无参事件', async () => {
    const view = mountReview();

    await view.get('[data-scope="cancel"]').trigger('click');
    await view.get('[data-scope="back"]').trigger('click');
    await view.get('[data-scope="confirm"]').trigger('click');

    expect(view.emitted('cancel')).toEqual([[]]);
    expect(view.emitted('back')).toEqual([[]]);
    expect(view.emitted('confirm')).toEqual([[]]);
  });

  // 等待确认时锁定全部按钮，真实禁用状态阻止重复事件。
  it('等待期间禁用全部按钮且不重复发送事件', async () => {
    const view = mountReview({ pending: true });

    for (const action of ['cancel', 'back', 'confirm']) {
      expect(isDisabled(view, action)).toBe(true);
      await view.get(`[data-scope="${action}"]`).trigger('click');
    }
    expect(view.emitted('cancel')).toBeUndefined();
    expect(view.emitted('back')).toBeUndefined();
    expect(view.emitted('confirm')).toBeUndefined();
  });

  // 外部无效标记只阻止确认，仍允许返回修改或取消。
  it('无效复核禁用确认但保留返回和取消', async () => {
    const view = mountReview({ invalid: true });

    expect(isDisabled(view, 'confirm')).toBe(true);
    expect(isDisabled(view, 'back')).toBe(false);
    expect(isDisabled(view, 'cancel')).toBe(false);
    await view.get('[data-scope="confirm"]').trigger('click');
    expect(view.emitted('confirm')).toBeUndefined();
  });

  // 冻结票据及原请求标识缺一都不可确认。
  it.each([
    ['缺失票据', { impact: { ...baseImpact, ticket: '' } }],
    ['缺失请求标识', { input: { ...baseInput, requestKey: '' } }],
    ['缺失角色', { input: { ...baseInput, roleId: 0 } }],
    ['未知动作', { input: { ...baseInput, action: 'UNKNOWN' } }],
  ])('%s 时禁止确认', (_name, props) => {
    const view = mountReview(props);

    expect(isDisabled(view, 'confirm')).toBe(true);
  });

  // 不完整的影响列表或非法十进制计数均不能绕过确认门禁。
  it.each([
    ['原范围', { before: undefined }],
    ['新范围', { after: undefined }],
    ['成员数', { members: '1.5' }],
    ['规则数', { rules: undefined }],
    ['任务数', { tasks: '-1' }],
  ])('%s 不完整时禁止确认', (_name, change) => {
    const view = mountReview({ impact: { ...baseImpact, ...change } });

    expect(isDisabled(view, 'confirm')).toBe(true);
  });

  // 成员动作必须对应成员，角色上限必须使用成员零值。
  it.each([
    ['LIMIT 携带成员', { action: 'LIMIT', userId: 43 }],
    ['ASSIGN 缺少成员', { action: 'ASSIGN', userId: 0 }],
    ['REVOKE 缺少成员', { action: 'REVOKE', userId: 0 }],
  ])('%s 时禁止确认', (_name, change) => {
    const view = mountReview({ input: { ...baseInput, ...change } });

    expect(isDisabled(view, 'confirm')).toBe(true);
  });
});
