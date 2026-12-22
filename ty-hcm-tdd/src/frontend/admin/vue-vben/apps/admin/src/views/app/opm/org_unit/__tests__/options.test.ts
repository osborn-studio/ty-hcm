// 组织与岗位抽屉共用同一批组织候选，不能把不可见的下级提升到根节点。
import { expect, it } from 'vitest';

import { leaderOptions, orgTree, orgTypes } from '../options';

// 后端按排序值返回，子节点可能排在上级之前。
const rows = [
  { code: 'A', id: 3, name: '运营部', parentId: 2, status: 'ON' },
  { id: 4, name: '停用公司', status: 'OFF' },
  { id: 2, name: '分部', parentId: 1, status: 'ON' },
  { id: 1, name: '公司', status: 'ON' },
  { code: 'B', id: 5, name: '运营部', parentId: 1, status: 'ON' },
  { id: 6, name: '不可用分支', parentId: 4, status: 'ON' },
];

// 同名部门展示稳定编码，选中值仍是编号。
it('岗位可从完整组织树中选择启用部门，保留父子关系与同名标识', () => {
  const tree = orgTree(rows);
  expect(tree).toHaveLength(1);
  expect(tree[0]?.children).toMatchObject([
    { children: [{ title: '运营部 · A', value: 3 }], value: 2 },
    { title: '运营部 · B', value: 5 },
  ]);
});

// 编辑时必须剔除当前节点及后代，不能污染重新打开时的组织列表。
it('变更上级时排除自身及后代，不影响下一次新建', () => {
  expect(orgTree(rows, 2)[0]?.children).toMatchObject([{ value: 5 }]);
  expect(orgTree(rows, 1)).toEqual([]);
  expect(orgTree(rows)[0]?.children).toHaveLength(2);
});

// 姓名可能相同或为空，登录名可辅助辨认。账号停用后不能再指定为负责人。
it('负责人只列出启用账号，显示姓名和登录名', () => {
  const users = [
    { id: 1, realname: '王敏', status: 'NORMAL', username: 'wang' },
    { id: 2, realname: '王敏', status: 'DISABLED', username: 'old' },
    { id: 3, status: 'NORMAL', username: 'chen' },
  ];
  expect(leaderOptions(users)).toEqual([
    { label: '王敏 · wang', value: 1 },
    { label: 'chen', value: 3 },
  ]);
});

// 当前 Ent 版本支持八类组织，不提供旧版前端特有的子公司和分公司类型。
it('组织类型与后端枚举保持一致且部门名称明确', () => {
  expect(orgTypes.map((item) => item.value)).toEqual([
    'COMPANY',
    'DIVISION',
    'DEPARTMENT',
    'TEAM',
    'PROJECT',
    'COMMITTEE',
    'REGION',
    'OTHER',
  ]);
  expect(orgTypes).toContainEqual({ label: '部门', value: 'DEPARTMENT' });
});
