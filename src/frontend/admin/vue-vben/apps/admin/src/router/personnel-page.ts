// 后端保留员工关系路径，组件按业务目录加载。
import type { ComponentRecordType } from '@vben/types';

// 仅映射约定的三种单据页面，不改菜单和浏览器地址。
export function personnelPage(path: string) {
  return path.replace(
    /^\/app\/personnel\/(entry|move|exit)\/index$/,
    '/app/personnel-$1/index',
  );
}

// 没有对应视图时沿用框架缺页处理，页面落地后自动加载。
export function registerPersonnelPages(pages: ComponentRecordType) {
  const paths = [
    'personnel/entry',
    'personnel/move',
    'personnel/exit',
    'my-entry',
    'workbench/pending',
    'workbench/mine',
    'workbench/handled',
    'roles/personnel-fields',
  ];
  // 注册组件不会新增路由，仍由后台菜单决定入口。
  for (const path of paths) {
    const component = `/app/${path}/index`;
    const page =
      pages[`../views${personnelPage(component)}.vue`] ??
      pages['../views/_core/fallback/not-found.vue'];
    if (page) pages[`../views${component}.vue`] = page;
  }
}
