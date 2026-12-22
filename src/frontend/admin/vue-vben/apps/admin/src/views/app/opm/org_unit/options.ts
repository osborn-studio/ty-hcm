// 沿用 Holo 13292f8c 的 org-unit.ts，按当前 Ent 支持的类型和顺序展示。
import type { Row } from '#/views/app/directory/model';

export const orgTypes = [
  { label: '公司', value: 'COMPANY' },
  { label: '事业部', value: 'DIVISION' },
  { label: '部门', value: 'DEPARTMENT' },
  { label: '团队', value: 'TEAM' },
  { label: '项目组', value: 'PROJECT' },
  { label: '委员会', value: 'COMMITTEE' },
  { label: '区域中心', value: 'REGION' },
  { label: '其他', value: 'OTHER' },
];

// 组织和岗位使用相同的启停枚举。
export const statusOptions = [
  { label: '启用', value: 'ON' },
  { label: '停用', value: 'OFF' },
];

// 沿用 Holo 的组织树选项，保留数值编号。
interface OrgChoice {
  children: OrgChoice[]; // 可选择的下级
  title: string; // 名称和组织编码
  value: number; // 组织编号
}

// Holo 原接口返回嵌套树。这里在授权范围内按父编号组装，兼容下级先返回。
export function orgTree(rows: Row[], current?: number): OrgChoice[] {
  const nodes = new Map<number, OrgChoice>();
  for (const { code, id, name, status } of rows) {
    if (!id || id === current || status !== 'ON') continue;
    const title = [name, code].filter(Boolean).join(' · ');
    nodes.set(id, { children: [], title, value: id });
  }
  // 不提升缺少上级的节点，排除停用分支及当前组织全部后代。
  const roots: OrgChoice[] = [];
  for (const { id, parentId } of rows) {
    const node = id && nodes.get(id);
    if (!node) continue;
    const siblings = parentId ? nodes.get(parentId)?.children : roots;
    siblings?.push(node);
  }
  return roots;
}

// 负责人须为当前可见的有效账号，使用登录名区分同名成员。
export function leaderOptions(rows: Row[]) {
  return rows.flatMap(({ id, realname, status, username }) => {
    if (!id || status !== 'NORMAL') return [];
    const label = [realname, username].filter(Boolean).join(' · ');
    return [{ label, value: id }];
  });
}
