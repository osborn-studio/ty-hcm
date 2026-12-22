// 沿用 Holo 13292f8c 的 position.ts，岗位类型以当前 Ent 枚举为准。
export const positionTypes = [
  { label: '普通岗', value: 'REGULAR' },
  { label: '管理岗', value: 'MANAGER' },
  { label: '领导岗', value: 'LEAD' },
  { label: '实习岗', value: 'INTERN' },
  { label: '合同岗', value: 'CONTRACT' },
  { label: '其他', value: 'OTHER' },
];

// 无组织查看权限时只允许编辑现有岗位的其他字段，保留其归属。
export function placementRules(id: number | undefined, available: number) {
  return { disabled: available === 0, required: !id || available > 0 };
}
