import type { Row } from '../../directory/model';

// 仅在完整选账目录接入企业历史。全部业务字段取自同一版本。
import type { OrgSnapshot, OrgTree } from '#/api/composables/enterprise-org';

import { ownerLabel, periodLabel } from '../../presentation';

// 只使用本次观察日、可见范围内唯一匹配的品牌。重复外码不推断。
export function visibleBrands(tree: OrgTree) {
  const labels = new Map<string, string | undefined>();
  for (const row of tree.items ?? []) {
    if (row.kind !== 'BRAND' || !row.brand || !row.node?.id) continue;
    labels.set(row.brand, labels.has(row.brand) ? undefined : row.node.name);
  }
  return labels;
}

// 允许读出子树不代表可以读取企业完整资料。
export function enabledHistory(codes: string[]) {
  return (
    codes.includes('hcm:books:enabled') &&
    !codes.includes('hcm:books:required') &&
    codes.includes('directory:org:read') &&
    codes.includes('directory:org:write')
  );
}

// 授权树只读展示，本地搜索不重新构造组织关系或名称。
export function historyPage(tree: OrgTree, keyword: string) {
  const org: Row[] = [];
  const brands = visibleBrands(tree);
  // 名称可重复，保留原有主键、父编号和各自的生效版本。
  for (const history of tree.items ?? []) {
    if (history.node?.id)
      org.push({
        ...history.node,
        history,
        brandName: brands.get(history.brand ?? ''),
      });
  }
  const query = keyword.trim().toLocaleLowerCase();
  const matches = (row: Row) =>
    [row.name, row.code].some((value) =>
      value?.toLocaleLowerCase().includes(query),
    );
  const rows = query ? org.filter((row) => matches(row)) : org;
  const roots = String(org.filter((row) => !row.parentId).length);
  return { org, rows, roots };
}

// 组织有效期只转换首个失效日，授权截止时刻仍按原值展示。
export function effectivePeriod(
  from?: string,
  until?: string,
  locale = 'zh-CN',
) {
  return periodLabel(from ?? '', until, locale);
}

// 业务列按历史快照显示，缺失姓名不得回填当前目录或内部编号。
export function historyCell(
  row: { brandName?: string; history?: Partial<OrgSnapshot> } & Pick<
    Row,
    'leaderId' | 'leaderName'
  >,
  key: string,
  t: (key: string) => string,
  options: { limited?: boolean; locale?: string } | string = {},
) {
  // 兼容只传语言的目录表格，受限标记来自本次读取。
  const { locale = 'zh-CN', limited = false } =
    typeof options === 'string' ? { locale: options } : options;
  const value = row.history;
  if (key === 'orgCategory')
    return value?.kind ? t(`orgKinds.${value.kind}`) : t('orgUnreadable');
  if (key === 'orgBrand') {
    if (value?.brand) return row.brandName || t('orgUnverified');
    // 只有明确不使用品牌的类型才报不适用，受限裁剪不得伪装成业务空值。
    if (['GROUP', 'SINGLE'].includes(value?.kind ?? ''))
      return t('orgNotApplicable');
    return t(limited ? 'orgHidden' : 'orgUnverified');
  }
  if (key === 'orgOwner') {
    if (row.leaderName) return ownerLabel(row.leaderName, 'ready', locale);
    return ownerLabel(undefined, row.leaderId ? 'failed' : 'empty', locale);
  }
  if (key === 'orgPeriod')
    return effectivePeriod(value?.from, value?.until, locale);
  if (key === 'orgPath') return value?.pathName || t('orgUnreadable');
}
