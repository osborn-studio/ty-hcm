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
const self = ['/app/my-entry', '/app/my-profile']; // 本人的两页
// 只看本店员工、没有单据要办的店长。
const store = [
  '/app/workbench',
  '/app/personnel',
  ...self.slice(1),
  '/app/more',
];
const keys = (pages: string[]) => navAreas(pages).map((area) => area.key);

it.each([
  ['经办', hr, ['today', 'people', 'handle', 'approve', 'more']],
  ['审批人', approver, ['today', 'approve', 'people', 'handle', 'more']],
  ['系统管理员', admin, ['today', 'role', 'user', 'org', 'more']],
  ['只看用户', [...admin.slice(0, 2), '/app/more'], ['today', 'user', 'more']],
  ['只有账套页', ['/app/books'], []],
  ['只有本人入职', self.slice(0, 1), ['self']],
  ['只有本人资料', self.slice(1), ['self']],
  ['普通员工两页都有', self, ['self']],
  ['店长', store, ['today', 'people', 'self', 'more']],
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

it('五个入口放满后不再加，本人的两页进更多', () => {
  expect(keys([...hr, ...self])).toEqual(keys(hr));
  expect(morePages([...hr, ...self])).toEqual([
    '/app/roles/personnel-fields',
    ...self,
  ]);
  expect(keys([...admin, ...self])).toHaveLength(5);
  // 当前页在更多里时，底栏亮的也是更多。
  const more = currentArea('/app/my-profile', navAreas([...hr, ...self]));
  expect(more?.key).toBe('more');
});

it('「我的」先到我的入职，没有待入职单时到我的资料', () => {
  expect(navAreas(self)[0]?.pages).toEqual(self);
  expect(navAreas(self.slice(1))[0]?.pages[0]).toBe('/app/my-profile');
  expect(currentArea('/app/my-profile', navAreas(store))?.key).toBe('self');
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

// 组织待办跟着组织走，不另占手机底栏的位置。
const orgDesk = '/app/opm/org_desk';
it('两样都管的人在组织里看到组织待办，底栏不超过五项', () => {
  const pages = [
    ...approver.slice(0, 4),
    '/app/opm/org_unit',
    '/app/opm/position',
    orgDesk,
    '/app/more',
  ];
  expect(keys(pages)).toEqual(['today', 'approve', 'org', 'more']);
  expect(navAreas(pages).find((area) => area.key === 'org')?.pages).toEqual([
    '/app/opm/org_unit',
    '/app/opm/position',
    orgDesk,
  ]);
  expect(currentArea(orgDesk, navAreas(pages))?.key).toBe('org');
});

it('没有组织和岗位页时，组织待办放进更多，不多出一个入口', () => {
  const pages = [...approver, orgDesk];
  expect(keys(pages)).toEqual(keys(approver));
  expect(morePages(pages)).toEqual([orgDesk]);
  expect(currentArea(orgDesk, navAreas(pages))?.key).toBe('more');
  // 只有人事待办的人也不会因此多出「组织」。
  expect(keys([...desk, orgDesk, '/app/more'])).not.toContain('org');
});

it('经办的中间三项已满时，组织几页都在更多里', () => {
  const pages = [...hr, '/app/opm/org_unit', orgDesk];
  expect(keys(pages)).toHaveLength(5);
  expect(morePages(pages)).toEqual([
    '/app/roles/personnel-fields',
    '/app/opm/org_unit',
    orgDesk,
  ]);
});
