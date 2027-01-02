// 外框各部分共用的本人页面、当前入口和页面名称。
import type { ShellPage } from './nav';

import { computed } from 'vue';
import { useRoute } from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { $t } from '#/locales';

import { currentArea, leafPages, navAreas } from './nav';

// 页面名称按地址取词条，后端只给中文名。
const names: Record<string, string> = {
  '/app/today': 'today',
  '/app/workbench': 'desk',
  '/app/workbench/pending': 'pending',
  '/app/workbench/mine': 'mine',
  '/app/workbench/handled': 'handled',
  // 员工和单据。
  '/app/personnel': 'people',
  '/app/personnel/entry': 'entry',
  '/app/personnel/move': 'move',
  '/app/personnel/exit': 'exit',
  // 系统管理。
  '/app/permission/role': 'role',
  '/app/roles/personnel-fields': 'fields',
  '/app/opm/user/list': 'user',
  '/app/opm/org_unit': 'unit',
  '/app/opm/position': 'position',
  '/app/opm/org_desk': 'orgDesk',
  '/app/books': 'books',
  // 本人的两页和放不下的页面。
  '/app/my-entry': 'myEntry',
  '/app/my-profile': 'myProfile',
  '/app/more': 'more',
};

/** 页面名称。没有词条的页面用后端给的名称。 */
export function pageName(page: ShellPage) {
  const key = names[page.path];
  return key ? $t(`osShell.pages.${key}`) : $t(page.name);
}

/** 菜单变化或换页时，入口和当前位置跟着变。 */
export function useShell() {
  const access = useAccessStore();
  const route = useRoute();
  const pages = computed(() => leafPages(access.accessMenus));
  const allowed = computed(() => pages.value.map((page) => page.path));
  const areas = computed(() => navAreas(allowed.value));
  // 只有本人两页的人没有今日，也就没有要查找的员工和单据。
  const working = computed(() =>
    areas.value.some((area) => area.key === 'today'),
  );
  const current = computed(() => currentArea(route.path, areas.value));
  // 同一入口下的几页，只有一页时不用切换。
  const siblings = computed(() => {
    const inside = current.value?.pages ?? [];
    if (inside.length < 2) return [];
    return inside.flatMap((path) =>
      pages.value.filter((page) => page.path === path),
    );
  });
  return { allowed, areas, current, pages, route, siblings, working };
}
