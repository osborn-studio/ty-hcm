// 只核对登录身份的页面，不看账套和菜单，谁登录了都能打开。
import { agentPages } from '#/stores/agent/visit';

export const PASSWORD_PATH = '/app/password'; // 本人修改密码
export const loginPages = [...agentPages, PASSWORD_PATH];
