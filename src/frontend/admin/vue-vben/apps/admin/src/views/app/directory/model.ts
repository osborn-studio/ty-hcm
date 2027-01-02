import type { HcmRole } from '#/api';
import type { OrgSnapshot } from '#/api/composables/enterprise-org';
import type {
  DirectoryChange,
  DirectoryItem,
} from '#/api/generated/hcm/identity/service/v1';

// 业务定义和历史版本只供原树展示，通用目录的变更掩码不提交附加数据。
export type Row = {
  brandName?: string; // 同一观察日内可见的品牌名称
  definition?: HcmRole; // 选账角色业务定义
  history?: OrgSnapshot; // 业务日组织版本
} & Partial<DirectoryItem>;
export type Resource = 'org' | 'position' | 'role' | 'user';
export type DirectoryOptions = Record<'permission' | Resource, Row[]>;

// 组织按本人获准的范围给。岗位候选还去掉了停用的，所以两种可能都要写。
const outside: Partial<Record<keyof DirectoryOptions, string>> = {
  org: 'outside',
  position: 'outsidePost',
};

/** 有编号却没有名字时用哪一条说明，不把编号给人看。 */
export function unseen(source: keyof DirectoryOptions) {
  return outside[source] ?? 'unread';
}

// 与服务端字段白名单对齐。登录名与开户密码另行处理。
const common = ['name', 'code', 'status', 'sortOrder', 'description'] as const;
const fields: Record<Resource, (keyof Row)[]> = {
  org: [
    ...common,
    'type',
    'parentId',
    'leaderId',
    'isLegalEntity',
    'registrationNumber',
    'taxId',
    'address',
    'phone',
    'email',
  ],
  position: [...common, 'type', 'headcount', 'orgUnitId'],
  role: [...common, 'permissionIds'],
  user: [
    'realname',
    'email',
    'phone',
    'status',
    'orgUnitIds',
    'positionIds',
    'roleIds',
  ],
};

// 每个草稿持有全新数组，取消编辑不能影响列表。
// 已有用户没有给出联系方式时补成空值，填了又清空就不算改动。
export function initial(kind: Resource, existing = false): Row {
  const base = { status: 'ON', sortOrder: 0 };
  switch (kind) {
    case 'org': {
      return { ...base, type: 'COMPANY' };
    }
    case 'position': {
      return { ...base, type: 'REGULAR', headcount: 0 };
    }
    case 'role': {
      return { ...base, permissionIds: [] };
    }
    case 'user': {
      const links = { orgUnitIds: [], roleIds: [], positionIds: [] };
      const contact = existing ? { phone: '', email: '' } : {};
      return { status: 'NORMAL', ...links, ...contact };
    }
  }
}

// 关联是集合，用户仅调整选中顺序不产生写入。
function stable(value: Row[keyof Row]) {
  return Array.isArray(value)
    ? JSON.stringify([...value].sort((a, b) => a - b))
    : value;
}

// 仅在白名单内生成掩码，显式清空时由 Protobuf 对应零值接收。
export function change(
  kind: Resource,
  old: Row,
  row: Row,
  key: string,
): DirectoryChange | undefined {
  const keys = [...fields[kind]];
  if (!old.id && kind === 'user') keys.push('username', 'password');
  return maskedChange(keys, old, row, key);
}

// 选账模式在原有用户字段外允许明确修改账号主岗和备注，旧目录维持原掩码。
export function bookUserChange(old: Row, row: Row, key: string) {
  const keys = [...fields.user];
  keys.push('primaryPositionId', 'description');
  if (!old.id) keys.push('username', 'password');
  return maskedChange(keys, old, row, key);
}

// 未改动的角色及所属组织不得因调整主岗被重复提交。
function maskedChange(
  keys: (keyof Row)[],
  old: Row,
  row: Row,
  key: string,
): DirectoryChange | undefined {
  const mask = keys.filter((k) =>
    old.id ? stable(old[k]) !== stable(row[k]) : row[k] !== undefined,
  );
  if (old.id && mask.length === 0) return;
  const data = Object.fromEntries(
    mask.map((k) => [k, row[k]]),
  ) as DirectoryItem;
  const version = old.id
    ? { id: old.id, expectedVersion: old.version, updateMask: mask }
    : {};
  return { data, requestKey: key, ...version } as DirectoryChange;
}

// 展示保留原始 uint64 文本，仅向分页控件提供安全数值。
export function pageTotal(text = '0') {
  return { text, size: Math.min(Number.MAX_SAFE_INTEGER, Number(text)) };
}
