// 资料权限范围只使用后端返回的获权总部和门店，不补造组织。
interface DirectoryRow {
  id?: number; // 组织编号
  name?: string; // 组织中文名称
  status?: string; // 当前状态
  type?: string; // 组织类别
}

// 左侧范围只包含有明确编号和名称的有效总部、门店。
export function storeOptions(rows: DirectoryRow[]) {
  return rows
    .filter(
      (row) =>
        row.id &&
        row.name?.trim() &&
        row.status === 'ON' &&
        ['HEADQUARTERS', 'STORE'].includes(row.type ?? ''),
    )
    .map((row) => ({ orgId: row.id ?? 0, name: row.name ?? '' }));
}
