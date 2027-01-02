import { selfPages } from './access-policy';
import { loginPages } from './login-pages';

// 待选或受限时不允许原有收藏地址越过后台规定的选账入口。
export function bookRoute(path: string, codes: string[], home?: string) {
  if (!codes.includes('hcm:books:enabled')) return;
  if (home !== '/app/books' && !codes.includes('hcm:books:required')) return;
  // 本人页面只核对登录身份，不使用账套里的任何权限。
  if (selfPages.includes(path)) return;
  // AI 工具的两个页面和修改密码同样只核对登录身份。
  if (loginPages.includes(path)) return;
  if (path !== '/app/books') return '/app/books';
}
