// 把组织树摊成一行一行，键盘上下走动和读屏的第几个都按这份顺序。

/** 一个组织和它的下级。 */
export interface OrgNode {
  /** 看得到的下级。 */
  children: OrgNode[];
  /** 组织编号。 */
  key: number;
  /** 显示的名称。 */
  title: string;
}

/** 当前露出来的一行。 */
export interface TreeRow {
  /** 第几层，从 0 起。 */
  depth: number;
  /** 组织编号。 */
  key: number;
  /** 没有下级。 */
  leaf: boolean;
  /** 已经展开。 */
  open: boolean;
  /** 上级编号，顶层没有。 */
  parent?: number;
  /** 同一层里的第几个。 */
  place: number;
  /** 同一层一共几个。 */
  size: number;
  /** 显示的名称。 */
  title: string;
}

/** 只摊开已展开的分支，收起的下级不出现。 */
export function treeRows(
  nodes: OrgNode[],
  open: ReadonlySet<number>,
  parent?: Pick<TreeRow, 'depth' | 'key'>,
): TreeRow[] {
  return nodes.flatMap((node, index) => {
    const row = {
      depth: parent ? parent.depth + 1 : 0,
      key: node.key,
      leaf: node.children.length === 0,
      open: open.has(node.key),
      parent: parent?.key,
      place: index + 1,
      size: nodes.length,
      title: node.title,
    };
    // 展开的紧跟着列出下级，顺序与看到的一致。
    return row.open && !row.leaf
      ? [row, ...treeRows(node.children, open, row)]
      : [row];
  });
}

/** 有下级的组织编号，用来全部展开。 */
export function branchKeys(nodes: OrgNode[]): number[] {
  return nodes.flatMap((node) =>
    node.children.length > 0 ? [node.key, ...branchKeys(node.children)] : [],
  );
}

/** 左右键：先展开或收起，已经到位就去下级或上级。 */
function sideways(key: string, rows: TreeRow[], at: number) {
  const row = rows[at];
  if (!row) return;
  const opening = key === 'ArrowRight';
  if (!row.leaf && row.open !== opening) return { toggle: row.key };
  if (opening) return row.leaf ? undefined : { focus: rows[at + 1]?.key };
  return row.parent ? { focus: row.parent } : undefined;
}

/** 按键以后去哪一行，或者展开收起哪一行。不认识的键不处理。 */
export function treeMove(key: string, rows: TreeRow[], current: number) {
  const at = rows.findIndex((row) => row.key === current);
  // 上下一行、第一行和最后一行，到头就停住。
  const steps: Record<string, number> = {
    ArrowDown: Math.min(at + 1, rows.length - 1),
    ArrowUp: Math.max(at - 1, 0),
    End: rows.length - 1,
    Home: 0,
  };
  if (key in steps) return { focus: rows[steps[key] ?? 0]?.key };
  if (key === 'ArrowLeft' || key === 'ArrowRight')
    return sideways(key, rows, at);
}
