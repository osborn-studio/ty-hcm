// 复用 Holo 13292f8c opm/user/list/user-drawer 的启用筛选、多选和编号回显。
// 候选由目录页统一加载，服务端按当前企业与目录权限过滤。
import type { Row } from '#/views/app/directory/model';

// 保留历史分配便于辨认，受保护和停用项不能作为新的分配。
export function linkOptions(
  rows: Row[],
  selected: number[] = [],
  orgs?: number[],
) {
  const keep = new Set(selected);
  const allowed = orgs && new Set(orgs);
  // 原有选择须保留展示，提交仍由服务端核验。
  return rows.flatMap((row) => {
    const { id, orgUnitId, status, protected: locked } = row;
    if (!id) return [];
    const disabled = status !== 'ON' || Boolean(locked);
    const outside = allowed && !allowed.has(orgUnitId ?? 0);
    if ((disabled || outside) && !keep.has(id)) return [];
    return [{ label: optionLabel(row), value: id, disabled }];
  });
}

// 同名资源通过编码区分。
function optionLabel({ name, code }: Row) {
  return [name, code].filter(Boolean).join(' · ');
}

// 选账模式只列出有效候选。已失配的旧岗单独提示，由经办人明确移除或恢复组织。
export function bookPositions(rows: Row[], draft: Row) {
  const options = linkOptions(rows, [], draft.orgUnitIds ?? []);
  const selected = new Set(draft.positionIds);
  const primary = options.filter(({ value }) => selected.has(value));
  const visible = new Set(primary.map(({ value }) => value));
  const excluded = rows.filter(
    ({ id }) => id && selected.has(id) && !visible.has(id),
  );
  const secondary = primary
    .filter(({ value }) => value !== draft.primaryPositionId)
    .map(({ label }) => label);
  return {
    options,
    primary,
    secondary,
    outside: excluded.map((row) => optionLabel(row)),
    current: [...visible],
    retained: [...selected].filter((id) => !visible.has(id)),
    rejected: new Set(excluded.map(({ id }) => id)),
  };
}

// 候选里没有的编号，不在查看范围或者已经停用。页面只说有几个，不显示编号。
export function hiddenIds(rows: Row[], selected: number[] = []) {
  const known = new Set(rows.map(({ id }) => id));
  return selected.filter((id) => !known.has(id));
}

// 清除旧主岗必须显式提交 0。避免在仍有多个兼岗时擅自指定新主岗。
export function selectPositions(draft: Row, positionIds: number[]): Row {
  const selected = draft.primaryPositionId;
  const primaryPositionId =
    selected && !positionIds.includes(selected) ? 0 : selected;
  return { ...draft, positionIds, primaryPositionId };
}

// 单选字段确定唯一主岗，所有其他岗位按兼岗展示。
export function validPrimary(draft: Row) {
  const ids = draft.positionIds ?? [];
  return ids.length > 0
    ? Boolean(draft.primaryPositionId && ids.includes(draft.primaryPositionId))
    : !draft.primaryPositionId;
}

// 只剩一个看不到的岗位时，由系统设为主岗，页面上没有可选的。
export function automaticPrimary(draft: Row, hidden: number[]) {
  return draft.positionIds?.length === 1 && hidden.length === 1;
}

// 用户调整组织时提示其手动处理原岗位，避免自动删除其他关联。
export function assignedOutsideOrg(
  rows: Row[],
  selected: number[] = [],
  orgs: number[] = [],
) {
  const assigned = new Set(selected);
  const allowed = new Set(orgs);
  return rows.some(
    ({ id, orgUnitId }) =>
      id && orgUnitId && assigned.has(id) && !allowed.has(orgUnitId),
  );
}

// 开户与平台按 UTF-8 字节核验登录名及初始密码。
const encoder = new TextEncoder();

// 多字节字符必须按存储字节数校验，不能仅依赖文本框字数限制。
export function validNotes(value = '') {
  return encoder.encode(value).length <= 1023;
}

// 平台精确匹配登录名，不自动修改用户输入。
export function validLogin(name: string) {
  return (
    name.length > 0 &&
    name.trim() === name &&
    encoder.encode(name).length <= 128
  );
}

// BCrypt 接受的初始口令长度上限为 72 字节。
export function validPassword(value: string) {
  const length = encoder.encode(value).length;
  return value.trim().length > 0 && length >= 12 && length <= 72;
}
