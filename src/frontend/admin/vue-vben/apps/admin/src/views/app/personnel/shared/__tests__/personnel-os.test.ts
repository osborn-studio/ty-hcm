// 共用视图改用公共组件后，核对状态图形、步骤、四种读取说法和清单页头。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import zh from '../../../../../locales/langs/zh-CN/personnel.json';
import PersonnelCompare from '../personnel-compare.vue';
import PersonnelHandover from '../personnel-handover.vue';
import PersonnelHistory from '../personnel-history.vue';
import PersonnelList from '../personnel-list.vue';
import PersonnelState from '../personnel-state.vue';
import PersonnelSteps from '../personnel-steps.vue';
import PersonnelTag from '../personnel-tag.vue';

// 人事词条取中文包，公共组件词条原样返回键名。
vi.mock('@vben/locales', () => ({
  $t: (key: string) =>
    key.startsWith('personnel.') ? Reflect.get(zh, key.slice(10)) : key,
}));
vi.mock(
  '../../../../../api',
  async () => import('../../../../../api/composables/personnel-labels'),
);
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
}));
// 全局按钮只保留原生行为。
const global = {
  components: { 'a-button': { template: '<button><slot /></button>' } },
};

// 红色只留给出错和退回，完成用对勾，其余是普通说明。
it('状态有图形和文字，不用组件库的颜色标签', () => {
  const kinds = [
    ['RETURNED', 'bad', '审批退回'],
    ['ENTERED', 'good', '已入职'],
    ['VERIFY', 'note', '待核验'],
    ['SUPPLEMENT', 'note', '待补交'],
  ] as const;
  for (const [value, kind, text] of kinds) {
    const view = mount(PersonnelTag, { props: { value } });
    expect(view.classes()).toContain(`os-status-${kind}`);
    expect(view.find('svg').exists()).toBe(true);
    expect(view.text()).toBe(text);
  }
  // 缺少字段不占位置。
  expect(mount(PersonnelTag).text()).toBe('');
});

// 单据步骤分清办完、正在办和还没到。
it('步骤按当前位置分三种，没有单据时不标当前步骤', () => {
  const steps = mount(PersonnelSteps, { props: { current: 2 } });
  const rows = steps.findAll('li').map((row) => row.classes()[0]);
  expect(rows).toEqual([
    'os-step-done',
    'os-step-done',
    'os-step-now',
    'os-step-wait',
    'os-step-wait',
    'os-step-wait',
  ]);
  expect(steps.get('ol').attributes('aria-label')).toBe(zh.stepsLabel);
  // 只介绍流程时，手机上不显示「最后一步」这种会看错的摘要。
  const plain = mount(PersonnelSteps);
  expect(plain.find('[aria-current]').exists()).toBe(false);
  expect(plain.classes()).toContain('personnel-steps-plain');
});

// 失败给出真实原因，不一律说成断网。
it('读取中、没有内容、读取失败三种说法不同', async () => {
  const empty = mount(PersonnelState, {
    props: { state: 'empty', emptyText: '没有符合条件的离职单' },
    global,
  });
  expect(empty.get('[role=status]').text()).toBe('没有符合条件的离职单');
  const loading = mount(PersonnelState, { props: { state: 'loading' } });
  expect(loading.get('[aria-busy=true]').text()).toContain('os.state.loading');
  // 已转译的原因原样显示，并能重新读取。
  const failed = mount(PersonnelState, {
    props: { state: 'failed', message: '网络中断，请重试' },
    global,
  });
  expect(failed.get('[role=alert]').text()).toContain('网络中断');
  expect(failed.text()).not.toContain('os.state.failedHint');
  await failed.get('button').trigger('click');
  expect(failed.emitted('retry')).toHaveLength(1);
});

// 收回权限和没有内容是两回事，不能写成没有符合条件。
it('没有权限时写明没有权限查看，仍可重新读取', async () => {
  const denied = mount(PersonnelState, {
    props: {
      emptyText: '没有符合条件的入职单',
      message: zh.denied,
      state: 'failed',
    },
    global,
  });
  expect(denied.text()).toContain('os.state.denied');
  expect(denied.text()).not.toContain('没有符合条件');
  await denied.get('button').trigger('click');
  expect(denied.emitted('retry')).toHaveLength(1);
});

// 读取成功后只显示业务内容。
it('读取成功时不留状态外框', () => {
  const ready = mount(PersonnelState, {
    props: { state: 'ready' },
    slots: { default: '<p>名单</p>' },
  });
  expect(ready.html()).toBe('<p>名单</p>');
});

// 一侧没有值时写明没有记录，冲突时分清谁的内容。
it('变化表写清现在和之后，冲突时写清最新和本次', () => {
  const rows = [{ label: '岗位', after: '店长' }];
  const change = mount(PersonnelCompare, { props: { rows } });
  expect(change.find('table.os-change').exists()).toBe(true);
  expect(change.text()).toContain('os.none');
  const conflict = mount(PersonnelCompare, { props: { conflict: true, rows } });
  const heads = conflict.findAll('thead th').map((cell) => cell.text());
  expect(heads).toEqual([zh.item, zh.latest, zh.draft]);
  expect(conflict.get('th[scope=row]').text()).toBe('岗位');
});

// 办理记录用时间线，没有时间的记录不补造时间。
it('办理记录用时间线，交接结果用状态图形', () => {
  const history = mount(PersonnelHistory, {
    props: { rows: [{ action: '发起入职', actor: '甲' }] },
  });
  expect(history.find('ol.os-timeline').exists()).toBe(true);
  expect(history.get('time').text()).toBe('');
  const handover = mount(PersonnelHandover, {
    props: { rows: [{ kind: 'SCHEDULE', state: 'CLOSED' }] },
  });
  expect(handover.find('td .os-status-good').exists()).toBe(true);
});

// 标题、说明和主按钮只在页面给出时显示，原有页面不受影响。
it('清单可带页头，页签沿用分段按钮', () => {
  const tabs = [{ key: 'A', label: '全部' }];
  const plain = mount(PersonnelList, { props: { active: 'A', tabs } });
  expect(plain.find('h1').exists()).toBe(false);
  expect(plain.get('.os-segment button').attributes('aria-pressed')).toBe(
    'true',
  );
  const titled = mount(PersonnelList, {
    props: { description: '3 件轮到你', title: '入职' },
    slots: { actions: '<button>发起入职</button>', default: '名单' },
  });
  expect(titled.get('h1').text()).toBe('入职');
  expect(titled.get('.os-page-actions').text()).toBe('发起入职');
  expect(titled.text()).toContain('3 件轮到你');
});
