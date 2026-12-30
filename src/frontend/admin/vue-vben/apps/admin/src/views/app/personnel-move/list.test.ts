// 图41至42的列表和选人，只接受后台明确授权。
import { expect, it } from 'vitest';

import { actionsFor, fieldsFor, kindsFor, moveFilters, moveTabs } from './list';

// 筛选传原工号与中文类型，零件数仍应展示。
it('按门店、类型和日期闭区间查询，区分审批卡住和已取消', () => {
  expect(
    moveFilters({
      keyword: ' 0018 ',
      storeId: '7',
      moveType: '临时支援',
      dates: ['2026-01-01', '2026-01-03'],
    }),
  ).toEqual({
    keyword: '0018',
    storeId: '7',
    moveType: '临时支援',
    from: '2026-01-01',
    to: '2026-01-03',
  });
});

// 提交和审批卡住独立计数。
it('审批卡住和已取消按服务端返回的数字显示', () => {
  expect(moveTabs({ 已取消: '0', 审批卡住: '1' }).map((x) => x.key)).toEqual([
    '全部',
    '待提交',
    '审批中',
    '审批卡住',
    '待生效',
    '没办成',
    '已生效',
    '已取消',
  ]);
  expect(moveTabs({ 已取消: '0' }).at(-1)?.count).toBe('0');
});

// 只有首份未送审稿可删，退回后即使混入旧动作也不展示。
it('退回、撤回和未获准的草稿均不可删除', () => {
  const row = {
    actions: ['DELETE', 'EDIT'],
    progress: '待提交',
    revisionNo: '1',
    generation: '0',
  };
  expect(actionsFor(row)).toContain('DELETE');
  expect(actionsFor({ ...row, revisionNo: '2' })).toEqual(['EDIT']);
  expect(actionsFor({ ...row, generation: '1' })).toEqual(['EDIT']);
  expect(actionsFor({ ...row, actions: ['EDIT'] })).toEqual(['EDIT']);
  expect(fieldsFor([{ staffNo: '0007' }])).toEqual(['staffNo']);
});

// 禁止因经办、接收或读权限出现未授权的工资动作。
it('只按本次详情动作和有效记录提供九类选择', () => {
  const actions = [
    'regularize',
    'transfer',
    'promote',
    'pay_change',
    'secondment',
    'relation_change',
  ];
  expect(
    kindsFor({
      actions,
      posts: [{ kind: 'PART_TIME' }, { kind: 'SECONDMENT' }],
    }),
  ).toHaveLength(9);
});
// 单一动作不能拼接出额外选择。
it('各类型保持独立的授权', () => {
  expect(kindsFor({ actions: ['secondment'] })).toEqual([
    'SECONDMENT',
    'PART_TIME',
  ]);
  expect(kindsFor({ actions: ['transfer'] })).toEqual(['TRANSFER']);
  expect(kindsFor({ actions: ['receive'] })).toEqual([]);
});

// 结果未明时只能查证。
it('不提供重复确认入口', () => {
  expect(
    actionsFor({
      progress: '正在核对结果',
      actions: ['VIEW', 'QUERY', 'APPLY', 'CONFIRM_CANCEL'],
    }),
  ).toEqual(['VIEW', 'QUERY']);
});

// 图41在空结果和首屏未读取时也保留七种进度。
it('七种进度独立，转请核查只接受异动专属动作', () => {
  expect(moveTabs().map((tab) => tab.key)).toContain('审批卡住');
  expect(moveTabs()).toHaveLength(8);
  expect(actionsFor({ actions: ['RECHECK', 'BLOCK', 'VIEW'] })).toEqual([
    'BLOCK',
    'VIEW',
  ]);
});

// P94 接手由单据上的直接授权决定，失效经办人的查看资格不代替接手。
it('接手授权仅在对应单据开放', () => {
  expect(actionsFor({ actions: ['VIEW', 'TAKE_OVER'] })).toEqual([
    'VIEW',
    'TAKE_OVER',
  ]);
  expect(actionsFor({ actions: ['VIEW'] })).toEqual(['VIEW']);
});
