// 状态写法只看图形种类和文字，颜色由公共组件决定。
import { expect, it, vi } from 'vitest';

import { progressMark, statusMark } from '../roster-mark';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

// 员工状态：快到最后工作日才用留意，其余用说明或完成。
it('员工状态按含义取图形，不再分红绿标签', () => {
  expect(statusMark('REGULAR')).toEqual({
    kind: 'good',
    text: 'personnel.status_REGULAR',
  });
  expect(statusMark('试用期')?.kind).toBe('note');
  expect(statusMark('EXITED')?.kind).toBe('note');
  for (const value of ['LEAVING', '待离职'])
    expect(statusMark(value)).toEqual({
      kind: 'warn',
      text: 'personnel.progress_LEAVING',
    });
  expect(statusMark()).toBeUndefined();
});

// 办理进度：出错和受阻才用问题图形。
it('办理进度受阻用问题图形，在办用说明图形，没有进度不占位置', () => {
  expect(progressMark('STAFF_CHECK')).toEqual({
    kind: 'bad',
    text: 'personnelRoster.staffCheck',
  });
  expect(progressMark('RESCHEDULE_BLOCKED')?.kind).toBe('bad');
  expect(progressMark('APPROVAL_BLOCKED')?.kind).toBe('bad');
  expect(progressMark('BLOCKED')).toEqual({
    kind: 'bad',
    text: 'personnel.progress_ARRIVAL_LOCKED',
  });
  expect(progressMark('APPROVING')).toEqual({
    kind: 'note',
    text: 'personnel.progress_PENDING',
  });
  expect(progressMark('NEW_STATE')).toBeUndefined();
  expect(progressMark()).toBeUndefined();
});
