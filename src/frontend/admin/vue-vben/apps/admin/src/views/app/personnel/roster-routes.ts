// 后端菜单中的办理入口，统一只携带本次名册的不透明键和业务类型。
export const rosterRoutes = {
  entry: 'PersonnelEntry', // 入职和重新入职
  rehire: 'PersonnelEntry', // 再次入职
  enroll: 'PersonnelRoster', // 启用时录入
  regularize: 'PersonnelMove', // 转正
  move: 'PersonnelMove', // 异动
  exit: 'PersonnelExit', // 离职
  profile: 'PersonnelRoster', // 修改个人资料
  merge: 'PersonnelRoster', // 合并档案
} as const;

// 定位失败时由目标页提示回花名册重选。
export function rosterTarget(kind: keyof typeof rosterRoutes, key?: string) {
  return { name: rosterRoutes[kind], query: { kind, key } };
}
