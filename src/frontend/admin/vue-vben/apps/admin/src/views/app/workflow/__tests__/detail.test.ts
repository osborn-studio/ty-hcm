// 草稿、待办和审批详情共用原单投影，人员编号不能冒充姓名。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import WorkDetail from '../work-detail.vue';
import { orgApproval, workDetail, workForm, workItem } from './fixtures';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

// UPDATE 原单展示更名、负责人调整及明确清空，差异不显示人员编号。
it('更名和明确清空负责人在原单及差异中正确展示', () => {
  const page = mount(WorkDetail, {
    props: {
      reason: '',
      query: '',
      detail: workDetail({
        item: workItem({
          caseId: '7',
          revision: 2,
          business: 'UPDATE',
          state: 'RETURNED',
          actions: ['REVISE'],
        }),
        form: workForm({
          business: 'UPDATE',
          fields: ['name', 'leaderId'],
          clearLeader: true,
          organization: orgApproval({
            action: 'UPDATE',
            name: '滨江旗舰店',
            leaderId: 0,
            reason: '组织调整',
          }),
        }),
      }),
      prior: workForm({
        business: 'UPDATE',
        organization: orgApproval({ name: '滨江店', leaderId: 88 }),
      }),
    },
  });
  expect(page.text()).toContain('滨江店');
  expect(page.text()).toContain('滨江旗舰店');
  expect(page.text()).toContain('leaderCleared');
  expect(page.text()).toContain('leaderUnreadable');
  expect(page.text()).not.toContain('88');
  page.unmount();
});

// MERGE 待办展示承接组织，并保留批准、派发、回执和撤回。
it('合并原单展示承接组织及全流程动作且不以编号代替姓名', () => {
  const page = mount(WorkDetail, {
    props: {
      reason: '',
      query: '',
      detail: workDetail({
        item: workItem({
          caseId: '9',
          revision: 3,
          business: 'MERGE',
          state: 'PENDING',
          execution: 'READY',
          actions: ['APPROVE', 'DISPATCH', 'WITHDRAW'],
        }),
        receipt: 'receipt-1',
        form: workForm({
          business: 'MERGE',
          organization: orgApproval({
            action: 'MERGE',
            name: '滨江店',
            leaderId: 88,
            mergeId: 32,
          }),
        }),
      }),
      prior: workForm({
        business: 'MERGE',
        organization: orgApproval({ name: '滨江店', leaderId: 77 }),
      }),
    },
  });
  expect(page.text()).toContain('merge');
  expect(page.text()).toContain('32');
  expect(page.text()).toContain('leaderUnreadable');
  expect(page.text()).not.toContain('88');
  expect(page.text()).not.toContain('77');
  for (const action of ['APPROVE', 'DISPATCH', 'WITHDRAW']) {
    expect(page.find(`[data-testid="work-${action}"]`).exists()).toBe(true);
  }
  expect(page.text()).toContain('receipt-1');
  page.unmount();
});
