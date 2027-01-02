// 有些查询按接口约定用 POST，只读不改。核对“没有写入”时只放过这里列出的完整地址。
import type { Request } from '@playwright/test';

const readOnly = new Set([
  '/admin/v1/agent-tokens/list', // 本人登录过的电脑，头像菜单据此显示「AI 工具」
  '/admin/v1/enterprise-users/agent-tokens/list', // 用户抽屉：登录过的电脑
  '/admin/v1/enterprise-users/feishu/read', // 用户抽屉：有没有绑定飞书
  '/admin/v1/enterprise-users/password-reset/read', // 用户抽屉：能不能重置密码
]);

/** 可能改动数据的请求返回地址，查询返回空。新接口没有列入时按写入算。 */
export function writePath(request: Request) {
  if (['GET', 'HEAD', 'OPTIONS'].includes(request.method())) return;
  const path = new URL(request.url()).pathname;
  return readOnly.has(path) ? undefined : path;
}
