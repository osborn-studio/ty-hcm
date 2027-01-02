// 顶栏入口只从后端下发的页面里挑，按本人能进的页面排中间三项。
import { expect, it } from 'vitest';

import { currentArea, leafPages, morePages, navAreas } from '../shell/nav';

// 各账号能进的页面，与后端菜单一致。
const desk = ['pending', 'mine', 'handled'].map((p) => `/app/workbench/${p}`);
const hr = [
  '/app/today',
  ...desk,
  '/app/roles/personnel-fields',
  '/app/personnel',
  '/app/personnel/entry',
  '/app/personnel/move',
  '/app/personnel/exit',
  '/app/more',
];
const approver = [
  '/app/today',
  ...desk,
  '/app/personnel',
  '/app/personnel/entry',
  '/app/more',
];
const admin = [
  '/app/workbench',
  '/app/opm/user/list',
  '/app/opm/org_unit',
  '/app/opm/position',
  '/app/permission/role',
  '/app/more',
];
const keys = (pages: string[]) => navAreas(pages).map((area) => area.key);

it.each([
  ['经办', hr, ['today', 'people', 'handle', 'approve', 'more']],
  ['审批人', approver, ['today', 'approve', 'people', 'handle', 'more']],
  ['系统管理员', admin, ['today', 'role', 'user', 'org', 'more']],
  ['只看用户', [...admin.slice(0, 2), '/app/more'], ['today', 'user', 'more']],
  ['只有账套页', ['/app/books'], []],
  ['只有本人入职', ['/app/my-entry'], []],
])('%s 看到的入口', (_name, pages, expected) => {
  expect(keys(pages)).toEqual(expected);
});

it('入口只含本人能进的页面，点入口先到第一页', () => {
  const handle = navAreas(approver).find((area) => area.key === 'handle');
  expect(handle?.pages).toEqual(['/app/personnel/entry']);
  expect(navAreas(hr).find((area) => area.key === 'handle')?.pages).toEqual([
    '/app/personnel/entry',
    '/app/personnel/move',
    '/app/personnel/exit',
  ]);
});

it('没有人事待办时今日就是工作台', () => {
  expect(navAreas(admin)[0]?.pages).toEqual(['/app/workbench']);
  expect(navAreas(hr)[0]?.pages).toEqual(['/app/today']);
});

it.each([
  ['/app/personnel', 'people'],
  ['/app/personnel/entry', 'handle'],
  ['/app/workbench/mine', 'approve'],
  ['/app/today', 'today'],
  ['/app/roles/personnel-fields', 'more'],
  ['/app/books', 'more'],
])('%s 归到 %s', (path, key) => {
  expect(currentArea(path, navAreas(hr))?.key).toBe(key);
});

it('入口放不下的页面都进更多，不重复也不漏', () => {
  expect(morePages(hr)).toEqual(['/app/roles/personnel-fields']);
  expect(morePages(approver)).toEqual([]);
  expect(morePages([...hr, '/app/new-page'])).toContain('/app/new-page');
});

it('从菜单树取出能打开的页面，分组和隐藏项不算', () => {
  const menu = (path: string, rest = {}) => ({ name: path, path, ...rest });
  const tree = [
    menu('/app', {
      children: [
        menu('/app/relations', { children: [menu('/app/personnel')] }),
        menu('/app/books', { show: false }),
        menu('/app/today'),
      ],
    }),
  ];
  expect(leafPages(tree).map((row) => row.path)).toEqual([
    '/app/personnel',
    '/app/today',
  ]);
});
