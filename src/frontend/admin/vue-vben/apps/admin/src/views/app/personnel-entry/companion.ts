// 各独立任务通过组件属性接收行定位，材料和本人资料不放入网址。
const groups: Record<string, string[]> = {
  verify: ['VERIFY', 'RETURN_FIELDS', 'SUBMIT', 'REVIEW_NAME'], // 核验与同名
  arrival: ['ARRIVED', 'VERIFY_DATE'], // 查验、核实报到
  reschedule: ['CHANGE_PLAN'], // 仅改计划
  intake: ['import'], // 批量导入
  blocked: [
    'TERMINATE',
    'CONTINUE',
    'REASSIGN',
    'EXCEPTION_RETURN',
    'LOOKUP',
    'CONTINUE_DATE',
    'END_DATE',
    'QUERY_DATE',
  ], // 受阻单
  approval: ['APPROVE', 'RETURN'], // 工作台审批
};

// 每个动作只由一个页面办理。
export function companion(action: string) {
  return Object.keys(groups).find((key) => groups[key]?.includes(action));
}
