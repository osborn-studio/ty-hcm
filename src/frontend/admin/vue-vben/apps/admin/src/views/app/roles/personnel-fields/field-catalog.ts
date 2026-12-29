import type { FieldPreview } from './field-matrix';

// 可设置范围和逐格允许值只从资料权限接口读取。
import type { PersonnelGroups } from '#/api';

// 生成接口及逐格元数据类型。
type FieldsApi = PersonnelGroups['fields'];
export type FieldPermission = NonNullable<FieldPreview['permissions']>[number];
export type FieldCompany = NonNullable<FieldPreview['companies']>[number];

// 首次只请求目录，不带公司键或门店号。
export async function readFieldCatalog(api: FieldsApi) {
  const result = await api.ReadFieldMatrix({ catalogOnly: true });
  return result.companies ?? [];
}

// 职责与资料必须同时匹配，不能借用其他格子的允许值。
export function fieldPermission(
  permissions: FieldPermission[],
  duty?: string,
  field?: string,
) {
  return permissions.find((row) => row.duty === duty && row.field === field);
}

// 缺少元数据时返回空集合，视图据此保持只读。
export function allowedCellStates(
  permissions: FieldPermission[],
  duty?: string,
  field?: string,
) {
  return fieldPermission(permissions, duty, field)?.allowed ?? [];
}
