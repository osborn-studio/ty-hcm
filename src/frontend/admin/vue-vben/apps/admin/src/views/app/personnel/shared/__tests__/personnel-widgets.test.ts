// 真实挂载公共视图，检查隐藏项、业务用语和用户输入转义。
import type { Component } from 'vue';
import { createApp } from 'vue';

import { expect, it, vi } from 'vitest';

import zh from '../../../../../locales/langs/zh-CN/personnel.json';
import PersonnelCompare from '../personnel-compare.vue';
import PersonnelHandover from '../personnel-handover.vue';
import PersonnelHistory from '../personnel-history.vue';
import PersonnelState from '../personnel-state.vue';
import PersonnelSteps from '../personnel-steps.vue';

// 词条直接从本项目中文包读取。
vi.mock('@vben/locales', () => ({
  $t: (key: string) => Reflect.get(zh, key.slice(10)),
}));
vi.mock(
  '../../../../../api',
  async () => import('../../../../../api/composables/personnel-labels'),
);

// 挂载后保留副本供断言，避免用例共享应用。
function render(component: Component, props: Record<string, unknown>) {
  const host = document.createElement('div');
  const app = createApp(component, props);
  app.component('a-tag', { template: '<span><slot /></span>' });
  app.component('a-button', { template: '<button><slot /></button>' });
  app.mount(host);
  const copy = host.cloneNode(true) as HTMLElement;
  app.unmount();
  return copy;
}

// 线稿的默认步骤和小抽屉的短步骤分别处理。
it('六步办理，当前步骤有语义，可按页面缩减', () => {
  const steps = render(PersonnelSteps, { current: 2 });
  expect(steps.querySelectorAll('li')).toHaveLength(6);
  expect(steps.querySelector('[aria-current="step"]')?.textContent).toContain(
    'HR 核验',
  );
  expect(
    render(PersonnelSteps, {
      steps: ['核验', '审批'],
      current: 1,
    }).querySelectorAll('li'),
  ).toHaveLength(2);
});

// 横向对照仅显示已有项，显式空值与完全缺项分开。
it('对照零和原金额，缺少两侧时整行省略', () => {
  const table = render(PersonnelCompare, {
    rows: [
      { label: '工资金额', before: '0', after: '4500.50' },
      { label: '银行卡' },
      { label: '说明', after: '<b>文字</b>' },
    ],
  });
  expect(table.textContent).toContain('4500.50');
  expect(table.textContent).toContain('0');
  expect(table.textContent).not.toContain('银行卡');
  expect(table.querySelector('b')).toBeNull();
});

// 只展示有权的动作和办理人。
it('办理记录按给定顺序呈现，意见是普通文本', () => {
  const history = render(PersonnelHistory, {
    rows: [
      {
        at: '12-22 15:00',
        action: 'APPROVE',
        actor: '甲',
        opinion: '<i>核实</i>',
      },
    ],
  });
  // 逐字检查动作、办理人和意见顺序。
  expect(history.textContent?.replaceAll(/\s/g, '')).toBe(
    '办理记录12-2215:00同意甲<i>核实</i>',
  );
  expect(history.querySelector('i')).toBeNull();
});

// 没有交接结果不能显示完成。
it('交接未知与已完成分开，缺少显示权不保留空表', () => {
  const handovers = render(PersonnelHandover, {
    rows: [
      { kind: 'SCHEDULE', owner: '甲' },
      { title: '交卡', state: 'CLOSED' },
    ],
  });
  expect(handovers.textContent?.replaceAll(/\s/g, '')).toBe(
    '交接清单事项负责人完成情况排班甲还没核对交卡已完成',
  );
  expect(render(PersonnelHandover, { rows: [] }).textContent).toBe('');
});

// 加载失败与没有结果不能混用。
it('只有成功空集合才出现空白文案', () => {
  const failed = render(PersonnelState, { state: 'failed' });
  expect(failed.textContent).toContain('加载失败，请重试');
  expect(failed.textContent).toContain('不代表没有数据');
  expect(failed.querySelector('button')).not.toBeNull();
  expect(
    render(PersonnelState, { state: 'loading' }).textContent,
  ).not.toContain('没有符合条件');
  expect(render(PersonnelState, { state: 'empty' }).textContent).toContain(
    '没有符合条件的员工',
  );
});

// 后台记录已是中文时直接显示，只记录确实不认识的代码。
it('办理记录兼容中文原文、已知动作与未登记代码', () => {
  const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  const actions = ['发起入职', '保存资料', 'APPROVE', 'NEW_CODE'];
  const history = render(PersonnelHistory, {
    rows: actions.map((action) => ({ action })),
  });
  const records = [...history.querySelectorAll('li')].map((row) =>
    row.textContent?.trim(),
  );
  expect(records).toEqual(['发起入职', '保存资料', '同意', '名称未设置']);
  expect(warn).toHaveBeenCalledOnce();
  expect(JSON.stringify(warn.mock.calls)).not.toContain('NEW_CODE');
  warn.mockRestore();
});
