// 图45的状态、授权列及冲突操作。
import { expect, it } from 'vitest';

import { actionsFor, exitTabs, fieldsFor } from './list';

// 七种进度由后台分别计数。
it('保留卡住和已取消，件数不从本页推算', () => {
  expect(
    exitTabs({ 审批卡住: '2', 已取消: '9' }).map((x) => [x.key, x.count]),
  ).toEqual([
    ['全部', undefined],
    ['待提交', undefined],
    ['审批中', undefined],
    ['审批卡住', '2'],
    ['待离职', undefined],
    ['没办成', undefined],
    ['已离职', undefined],
    ['已取消', '9'],
  ]);
});

// 不依据进度拼出授权。
it('无权的原因、交接和操作整列消失', () => {
  expect(
    fieldsFor([
      { staffNo: '0002', actions: ['OTHER_ACTION'], progress: '已离职' },
    ]),
  ).toEqual(['staffNo', 'progress']);
});

// 已提交的改动仍在审批或受阻时只按原日展示。
it('办理中的改动不允许确认或再改动', () => {
  const actions = [
    'VIEW',
    'CONFIRM_EXIT',
    'RESCHEDULE_EXIT',
    'CANCEL_EXIT',
    'WITHDRAW_CHANGE',
  ];
  expect(actionsFor({ actions, changePending: true })).toEqual([
    'VIEW',
    'WITHDRAW_CHANGE',
  ]);
});

// 截止日以后台判断为准。
it('已过最后工作日先确认再更正', () => {
  const actions = [
    'VIEW',
    'CONFIRM_EXIT',
    'RESCHEDULE_EXIT',
    'CANCEL_EXIT',
    'RESTORE_EXIT',
  ];
  expect(
    actionsFor({ actions, tab: '待离职', situation: '已过最后工作日，待确认' }),
  ).toEqual(['VIEW', 'CONFIRM_EXIT']);
});

// 办理失败、未明结果不得提前恢复。
it('结果未明只能查询，恢复受阻仍以原单为准', () => {
  expect(
    actionsFor({
      actions: ['QUERY', 'CONFIRM_EXIT', 'DELETE'],
      progress: '正在核对结果',
    }),
  ).toEqual(['QUERY']);
  expect(
    actionsFor({
      tab: '已离职',
      changePending: true,
      actions: ['VIEW', 'RESTORE_EXIT'],
    }),
  ).toEqual(['VIEW']);
});

// 改派卡住的审批由工作台处理，交接中的同名动作不能出现在原单上。
it('审批卡住只展示工作台入口，不把交接操作误当作原单动作', () => {
  const row = {
    actions: ['REASSIGN', 'CONTINUE', 'NOTE', 'CLOSE', 'TERMINATE'],
  };
  expect(actionsFor(row)).toEqual([]);
  expect(fieldsFor([row])).toEqual(['situation']);
});
