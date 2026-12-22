// 列表行来自后端已授权树，搜索只补齐可见的祖先。
import type { Row } from '../../directory/model';

export interface PanelNode {
  children: PanelNode[];
  key: number;
  title: string;
}

// 先建索引再关联，支持乱序返回与同名组织。
export function panelTree(all: Row[], matches: Row[]) {
  const byId = new Map(all.map((row) => [row.id, row]));
  const keep = new Map<number, PanelNode>();
  for (const hit of matches) {
    let id = hit.id;
    while (id && !keep.has(id)) {
      const row = byId.get(id);
      if (!row) break;
      keep.set(id, { key: id, title: row.name ?? '', children: [] });
      id = row.parentId;
    }
  }
  return linkNodes(all, keep);
}

// 展示根只由这次返回的父标识产生，不修改源记录。
function linkNodes(all: Row[], nodes: Map<number, PanelNode>) {
  const roots: PanelNode[] = [];
  for (const row of all) {
    const node = row.id && nodes.get(row.id);
    if (!node) continue;
    if (row.parentId) nodes.get(row.parentId)?.children.push(node);
    else roots.push(node);
  }
  return roots;
}

// 刷新及变更日期后保留合法选择，收权时立即释放原详情。
export function selectVisible(id: number | undefined, rows: Row[]) {
  return id && rows.some((row) => row.id === id) ? id : rows[0]?.id;
}
