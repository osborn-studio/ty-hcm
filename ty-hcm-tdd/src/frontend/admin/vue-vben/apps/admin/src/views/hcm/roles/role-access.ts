// 管理接口明确收权后，保留本人工作台及无关的业务权限。
interface Entry {
  /** 本组的可见子菜单。 */
  children?: Entry[];
  /** 导航路径。 */
  path: string;
  /** 分组默认入口。 */
  redirect?: unknown;
}

/** 用户资料在重新登录后会更换。即使账号相同，也不让旧响应覆盖新会话。 */
export function currentDenial(
  code: number,
  original: unknown,
  current: unknown,
) {
  return code === 403 && !!original && original === current;
}

/** 去掉已收权的账号和角色管理页，不修改原菜单。 */
function trimMenus<T extends Entry>(menus: T[]): T[] {
  const result: T[] = [];
  // 仅移除该模块，不影响其他应用。
  for (const item of menus) {
    if (item.path === '/hcm/roles' || item.path === '/hcm/accounts') continue;
    const next = { ...item };
    // 旧管理入口不能继续充当默认跳转。
    if (next.redirect === '/hcm/roles' || next.redirect === '/hcm/accounts') {
      next.redirect = '/hcm/home';
    }
    if (item.children?.length) {
      next.children = trimMenus(item.children);
      if (next.children.length === 0) continue;
    }
    result.push(next);
  }
  return result;
}

/** 只有服务端能重新授予这些管理能力。 */
export function remainingAccess<T extends Entry>(codes: string[], menus: T[]) {
  return {
    codes: codes.filter(
      (code) =>
        ![
          'hcm:account:manage',
          'hcm:account:read',
          'hcm:role:manage',
          'hcm:role:read',
        ].includes(code),
    ),
    menus: trimMenus(menus),
  };
}
