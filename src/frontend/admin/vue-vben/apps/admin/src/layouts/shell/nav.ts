// 顶栏和手机底栏共用的五个入口。只从后端下发的页面里挑，不按角色猜权限。
import type { MenuRecordRaw } from '@vben/types';

import type { OsIconName } from '#/components/os/icons';

/** 一个能打开的页面。 */
export interface ShellPage {
  /** 后端给的名称。 */
  name: string;
  /** 页面地址。 */
  path: string;
}

/** 一个入口，下面可以有几页。 */
export interface ShellArea {
  /** 图标名。 */
  icon: OsIconName;
  /** 入口的固定代号，名称按它取词条。 */
  key: string;
  /** 本人能进的页面，第一页是点入口时打开的页面。 */
  pages: string[];
}

export const todayPage = '/app/today'; // 有人事待办的人
export const deskPage = '/app/workbench'; // 没有人事待办的人
export const morePage = '/app/more'; // 放不下的页面
// 两样都管的人才有。跟着组织和岗位走，单独一页时放进更多，不另占一个入口。
export const orgDeskPage = '/app/opm/org_desk';

// 中间三项的全部候选，页面按常用程度排。
const areas: Record<string, { icon: OsIconName; pages: string[] }> = {
  // 员工和单据。
  people: { icon: 'person', pages: ['/app/personnel'] },
  handle: {
    icon: 'flow',
    pages: [
      '/app/personnel/entry',
      '/app/personnel/move',
      '/app/personnel/exit',
    ],
  },
  approve: {
    icon: 'document',
    pages: [
      '/app/workbench/pending',
      '/app/workbench/mine',
      '/app/workbench/handled',
    ],
  },
  // 系统管理。
  role: {
    icon: 'lock',
    pages: ['/app/permission/role', '/app/roles/personnel-fields'],
  },
  user: { icon: 'person', pages: ['/app/opm/user/list'] },
  org: { icon: 'team', pages: ['/app/opm/org_unit', '/app/opm/position'] },
  // 本人的两页。有待入职单时先到我的入职。
  self: { icon: 'me', pages: ['/app/my-entry', '/app/my-profile'] },
};
const admin = ['role', 'user', 'org'];
// 第一个入口依次找今日、工作台、待办，取本人能进的第一个。
const firstPages = [todayPage, deskPage, '/app/workbench/pending'];

/** 从菜单树取出能打开的页面，分组和隐藏项不算。 */
export function leafPages(menus: MenuRecordRaw[]): ShellPage[] {
  return menus.flatMap((row) => {
    if (row.show === false) return [];
    if (row.children?.length) return leafPages(row.children);
    return [{ name: row.name, path: row.path }];
  });
}

/** 取一个入口里本人能进的页面，一页都没有就没有这个入口。 */
function area(key: string, allowed: string[]): ShellArea[] {
  const found = areas[key];
  const pages = found?.pages.filter((path) => allowed.includes(path)) ?? [];
  if (!found || pages.length === 0) return [];
  if (key === 'org' && allowed.includes(orgDeskPage)) pages.push(orgDeskPage);
  return [{ icon: found.icon, key, pages }];
}

/** 能办两类以上单据的是经办，先看员工；其余先看审批。 */
function order(allowed: string[]) {
  const handled = area('handle', allowed)[0]?.pages.length ?? 0;
  const daily =
    handled > 1
      ? ['people', 'handle', 'approve']
      : ['approve', 'people', 'handle'];
  return [...daily, ...admin];
}

/** 五个入口：今日、中间三项、更多。没有今日的人只有「我的」。 */
export function navAreas(allowed: string[]): ShellArea[] {
  const today = firstPages.find((path) => allowed.includes(path));
  if (!today) return area('self', allowed);
  return [
    { icon: 'today', key: 'today', pages: [today] },
    // 位置有空才放「我的」，放满时它的两页进更多。
    ...[...order(allowed), 'self']
      .flatMap((key) => area(key, allowed))
      .slice(0, 3),
    { icon: 'more', key: 'more', pages: [morePage] },
  ];
}

/** 「我的」下面本人能进的页面。 */
export function selfArea(allowed: string[]) {
  return area('self', allowed)[0]?.pages ?? [];
}

/** 当前页归哪个入口，不在入口里的页面归更多。 */
export function currentArea(path: string, nav: ShellArea[]) {
  return (
    nav.find((item) => item.pages.includes(path)) ??
    nav.find((item) => item.key === 'more')
  );
}

/** 五个入口没放下的页面。 */
export function morePages(allowed: string[]) {
  const shown = new Set(navAreas(allowed).flatMap((item) => item.pages));
  return allowed.filter((path) => !shown.has(path));
}
