// 换成公共组件后的展示：空值写清楚、只有一个主按钮、改了什么并排看。
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, expect, it, vi } from 'vitest';

import { messages } from '../messages';
import { timeText } from '../presentation';
import WorkDetail from '../work-detail.vue';
import WorkEditor from '../work-editor.vue';
import WorkRules from '../work-rules.vue';
import WorkflowDesk from '../workflow-desk.vue';
import {
  orgApproval,
  workChoice,
  workDetail,
  workForm,
  workItem,
  workRules,
} from './fixtures';

const api = vi.hoisted(() => ({
  WorkflowChange: vi.fn(),
  WorkflowDesk: vi.fn(),
  WorkflowDetail: vi.fn(),
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseWorkflow: api } }));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));

beforeEach(() => vi.resetAllMocks());

// 一张没填全的原单。
function sparse(actions: string[]) {
  return workDetail({
    form: workForm({ organization: orgApproval({ name: '合成门店' }) }),
    item: workItem({ actions, caseId: '7', state: 'PENDING', title: '新增' }),
  });
}

it('没有值时写没有记录，不画横线', () => {
  const page = mount(WorkDetail, {
    props: { detail: sparse([]), query: '', reason: '' },
  });
  expect(page.text()).toContain('none');
  expect(page.text()).not.toContain('—');
  expect(page.text()).not.toContain('undefined');
});

it('能办几件事时也只有一个主按钮', () => {
  const page = mount(WorkDetail, {
    props: {
      detail: sparse(['RETURN', 'APPROVE', 'DISPATCH']),
      query: '',
      reason: '',
    },
  });
  expect(page.findAll('.ant-btn-primary')).toHaveLength(1);
  expect(page.get('[data-testid="work-APPROVE"]').classes()).toContain(
    'ant-btn-primary',
  );
});

// 别人先保存时，两边的内容并排看，不能提交覆盖。
it('保存冲突时列出两边的差别，负责人不显示编号', () => {
  const mine = workForm({
    business: 'CREATE',
    objectId: 'scope-1',
    organization: orgApproval({ kind: 'STORE', leaderId: 88, name: '甲店' }),
  });
  const page = mount(WorkEditor, {
    props: {
      conflict: workDetail({
        form: workForm({
          ...mine,
          organization: orgApproval({
            kind: 'DEPARTMENT',
            leaderId: 77,
            name: '乙店',
          }),
        }),
        item: workItem({ caseId: '7', version: '5' }),
      }),
      desk: {
        forms: [workChoice({ business: 'CREATE', id: 'scope-1' })],
      } as never,
      existing: true,
      modelValue: mine,
    },
  });
  const rows = page.findAll('tbody tr').map((row) => row.text());
  expect(rows.some((x) => x.includes('乙店') && x.includes('甲店'))).toBe(true);
  expect(page.text()).not.toContain('88');
  expect(page.text()).not.toContain('77');
  expect(
    page.get('[data-testid="work-save"]').attributes('disabled'),
  ).toBeDefined();
});

it('读取时写正在读取，权限被收回后收起内容并说明', async () => {
  let reject!: (reason: unknown) => void;
  api.WorkflowDesk.mockReturnValueOnce(
    new Promise((_, fail) => {
      reject = fail;
    }),
  );
  const page = mount(WorkflowDesk, { props: { bookId: '1' } });
  await flushPromises();
  expect(page.text()).toContain('os.state.loading');
  reject({ code: 403 });
  await flushPromises();
  expect(page.text()).not.toContain('os.state.loading');
  expect(page.get('[role="alert"]').text()).toContain('changed');
  page.unmount();
});

it('已发布的规则写清审批顺序，没有规则时写没有', () => {
  const rule = { business: 'CREATE', id: '3', nodes: [{ mode: 'MANAGER' }] };
  const some = mount(WorkRules, {
    props: { rules: workRules({ rules: [rule] as never }) },
  });
  expect(some.get('[data-testid="work-rule"]').text()).toContain('MANAGER');
  expect(some.text()).not.toContain('—');
  const none = mount(WorkRules, { props: { rules: workRules({}) } });
  expect(none.text()).toContain('empty');
});

it('中英文词条一一对应', () => {
  expect(Object.keys(messages['en-US'])).toEqual(
    Object.keys(messages['zh-CN']),
  );
});

it('办理时间只写到秒，没有时间写没有记录', () => {
  const say = (key: string) => key;
  const text = timeText(say, '2027-01-02T08:03:26.791428Z', 'zh-CN');
  expect(text).toMatch(/^2027-01-\d\d \d\d:03:26（.+）$/u);
  expect(timeText(say)).toBe('none');
});
