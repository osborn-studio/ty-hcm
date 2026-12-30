// 工作台只翻译人员异动的默认事项名称，不更改角色、目录、作用范围或权限。
const executionNames: Record<string, string> = {
  term_execute: 'termExecute', // 任职条件
  secondment_execute: 'supportExecute', // 支援与兼岗
  transfer_execute: 'transferExecute', // 调动
  pay_execute: 'payExecute', // 调薪
};

// 已配置的业务名称优先，同形代码不跨模块替换。
export function moveScopeName(itemId?: string, itemName?: string) {
  if (!itemId?.startsWith('per.')) return;
  const action = itemId.slice(4);
  if (itemName === `异动${action}` && Object.hasOwn(executionNames, action))
    return executionNames[action];
}
