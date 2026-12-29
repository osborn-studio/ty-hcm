// 只使用当前选岗日期获授权的公司、门店和岗位，名称缺失不展示编号。
import type { Employee, Position } from './intent';
import type { Kind } from './list';
import type { Post } from './rules';

import { directoryChoices } from '../personnel-entry/scopes';

type Scope = {
  objectId?: string; // 门店的实际办理范围
} & NonNullable<Parameters<typeof directoryChoices>[0]>[number];

// 门店必须按所属公司选择，禁止跨公司拼接选项。
export function directory(scopes: Scope[] = []) {
  const { companies, stores } = directoryChoices(scopes);
  function forCompany(company?: string) {
    return stores
      .filter((s) => s.company === company)
      .map(({ value, label }) => ({
        label,
        value,
        objectId: scopes.find((s) => s.company === company && s.store === value)
          ?.objectId,
      }));
  }
  return { companies, forCompany };
}

// 只使用本店完整选岗选项。
export function eligible(options: Position[], store?: string) {
  return options.filter(
    (p) =>
      p.store === store &&
      p.position &&
      p.positionName &&
      p.department &&
      p.departmentName,
  );
}

// 主兼岗以原显示名区分。
export function postName(post: Post) {
  return [post.names?.store, post.names?.position].filter(Boolean).join(' · ');
}

// 变动前只列当前业务所涉项目。
export function original(row: Employee, kind: Kind) {
  const names = row.names ?? {};
  const entries = { ...names, probationEnd: row.fields?.probationEnd };
  const keys: Record<string, string[]> = {
    PROBATION: ['status', 'probationEnd'],
    TRANSFER: ['company', 'department', 'store', 'position', 'payGroup'],
    RELATION: ['relation', 'payGroup', 'status', 'probationEnd'],
    PAY: ['payGroup'],
  };
  const selected = keys[kind] ?? ['store', 'position'];
  return Object.fromEntries(
    Object.entries(entries).filter(
      ([key, value]) => selected.includes(key) && value,
    ),
  );
}

// 控件在候选丢失时会回显原键，只传入有业务名称的选项。
export function selectionKey(
  value: string | undefined,
  options: { label: string; value: string }[],
) {
  return options.find((item) => item.value === value && item.label)?.value;
}
