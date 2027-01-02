// 卡住的单据：原因、能办的人和怎么处理都要看得见，缺的权限不写空行。
import { mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import Panel from './index.vue';

const api = vi.hoisted(() => ({
  ListReassignmentCandidates: vi.fn(),
  ReadPersonnelPageCompare: vi.fn(),
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('vue-router', () => ({
  useRouter: () => ({ hasRoute: () => true, push: vi.fn() }),
}));
vi.mock('#/api', async () => ({
  ...(await import('../../../../../api/composables/personnel-command')),
  ...(await import('../../../../../api/composables/personnel')),
  ...(await import('../../../../../api/composables/personnel-groups')),
  usePersonnel: () => ({ approval: api }),
}));
// 公共流程部件另有测试，这里只留插槽。
vi.mock('../../../personnel/shared', () => ({
  PersonnelHistory: { template: '<i/>' },
  PersonnelState: {
    props: ['message', 'state'],
    template: '<main>{{message}}<slot v-if="state===\'ready\'"/></main>',
  },
  PersonnelSteps: { template: '<ol/>' },
}));
vi.mock('../../../personnel/approval/fields.vue', () => ({
  default: { template: '<dl/>' },
}));
vi.mock('./decision-bar.vue', () => ({
  default: { props: ['names'], template: '<footer>{{names}}</footer>' },
}));

// 合成的一张没人能批的单据。
const row = {
  blockedReason: '原审批人已离职',
  blockedStep: '审批',
  caseId: '9',
  generation: 1,
  kind: 'ENTRY',
  revision: 1,
  version: '2',
};
beforeEach(() => vi.resetAllMocks());

// 读取完详情和名单再断言。
async function show(actions: string[]) {
  api.ReadPersonnelPageCompare.mockResolvedValue({ comparison: { actions } });
  const view = mount(Panel, {
    global: {
      stubs: {
        AButton: { template: '<button><slot/></button>' },
        APagination: true,
      },
    },
    props: { row, zone: 'UTC' },
  });
  await vi.waitFor(() => expect(view.html()).toContain('footer'));
  return view;
}

it('写清为什么卡住，能办的人逐个列出', async () => {
  api.ListReassignmentCandidates.mockResolvedValue({
    items: [
      { canApprove: true, name: '合成甲', scopes: ['一店', '二店'] },
      { canApprove: true, name: '合成乙' },
    ],
    total: '2',
  });
  const view = await show(['REASSIGN']);
  expect(view.get('[role=alert]').text()).toContain('原审批人已离职');
  const people = view.findAll('li');
  expect(people).toHaveLength(2);
  expect(people[0]?.text()).toContain('一店personnelBlocked.separator二店');
  expect(people[0]?.text()).toContain('osMoves.blocked.canApprove');
  // 没有返回范围时不留空标签。
  expect(people[1]?.text()).not.toContain('personnelBlocked.scope');
});

it('没有人能接手时给出怎么处理，不显示空名单', async () => {
  const view = await show([]);
  expect(view.find('li').exists()).toBe(false);
  expect(view.text()).toContain('personnelBlocked.how');
  expect(view.text()).toContain('personnelBlocked.guide.');
});
