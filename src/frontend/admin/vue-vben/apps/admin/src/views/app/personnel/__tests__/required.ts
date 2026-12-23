// 缺少应出现的元素时明确失败，不能跳过交互。
export function required<T>(node: null | T): T {
  if (!node) throw new Error('页面缺少预期控件');
  return node;
}
