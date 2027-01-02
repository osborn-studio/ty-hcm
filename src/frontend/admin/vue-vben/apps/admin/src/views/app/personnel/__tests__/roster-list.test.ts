// 手机清单每条写什么：与电脑表格同一分段的口径一致，不重复说待入职。
import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import RosterList from '../roster-list.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 只换分段和员工资料，其余用真实组件。
function show(tab: string, row: object) {
  return mount(RosterList, {
    global: { stubs: { 'a-button': { template: '<button><slot/></button>' } } },
    props: { page: 1, pages: 1, rows: [row], tab },
  });
}

it('待入职只写办理进度，已在分段里说明的状态不再重复', () => {
  const row = {
    actions: ['VIEW_ENTRY'],
    caseId: '07',
    fields: { date: '2027-01-02', name: '合成报到员', status: 'PENDING' },
    progress: 'BLOCKED',
  };
  const marks = show('PENDING', row).findAll('.os-status');
  expect(marks.map((mark) => mark.text())).toEqual([
    'personnel.progress_ARRIVAL_LOCKED',
  ]);
  expect(marks[0]?.classes()).toContain('os-status-bad');
  expect(show('ALL', row).findAll('.os-status')).toHaveLength(2);
});
