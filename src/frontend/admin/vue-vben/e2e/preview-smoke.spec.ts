// 本机预览冒烟。只读，不办理、不保存，可以反复跑。
import type { Page } from '@playwright/test';

import type { Drawn } from './shell.tools';

import { expect, test } from '@playwright/test';

import { people } from './preview/sensitive';
import {
  answered,
  applicant,
  guarded,
  preview,
  quiet,
  signIn,
} from './preview/session';
import { drawnEntries } from './shell.tools';

guarded();

// 后端下发的菜单节点。
interface Menu {
  children?: Menu[]; // 下级菜单
  meta?: { title?: string }; // 显示名
  path?: string; // 页面地址
}

// 一种账号登录后的菜单要求。
interface Role {
  barred: string[]; // 不能出现的菜单
  id: string; // 用例编号
  must: string[]; // 必须出现的菜单
  name: string; // 给人看的身份
  user?: string; // 登录名，待入职专号从预览目录读取
}

// 人事办理入口。没有对应授权时一个也不能出现。
const work = ['花名册', '员工入职', '员工异动', '员工离职', '资料权限'];

// 后端菜单名对应的页面地址，和新版顶栏、第二行、更多页上的名称。
const places: Record<string, Drawn> = {
  员工入职: { name: '入职', path: '/app/personnel/entry' },
  员工异动: { name: '异动', path: '/app/personnel/move' },
  员工离职: { name: '离职', path: '/app/personnel/exit' },
  我的入职: { name: '我的入职', path: '/app/my-entry' },
  我的待办: { name: '我的待办', path: '/app/workbench/pending' },
  花名册: { name: '员工清单', path: '/app/personnel' },
  资料权限: { name: '资料权限', path: '/app/roles/personnel-fields' },
};
// 前端自己加的两个汇总页，只引用本人已有的页面。
const summaries = ['/app/today', '/app/more'];
const scopes = '/app/my-scopes'; // 同样由前端加，只看本人的授权范围

// 预期按菜单下发代码和预览夹具的授权整理，已在预览里逐个账号跑过。
const roles: Role[] = [
  // 经办 HR 能进全部人事页面。
  {
    barred: [],
    id: 'SMK-03',
    must: ['我的待办', ...work],
    name: '经办 HR',
    user: 'unified_member',
  },
  // 负责人只看名册和入职进度。
  {
    barred: ['员工异动', '员工离职', '资料权限'],
    id: 'SMK-04',
    must: ['花名册', '员工入职'],
    name: '一店负责人',
    user: 'reviewer_store',
  },
  // 现有夹具多给了到岗确认人经办查看权，所以这里不断言花名册。
  {
    barred: ['员工异动', '员工离职', '资料权限'],
    id: 'SMK-05',
    must: ['员工入职'],
    name: '到岗确认人',
    user: 'reviewer_arrival',
  },
  // 审批人只有工作台。
  // 审批人另有确认离职的权限，所以有员工离职，没有其余办理入口。
  {
    barred: ['花名册', '员工入职', '员工异动', '资料权限'],
    id: 'SMK-06',
    must: ['我的待办', '员工离职'],
    name: '独立审批人',
    user: 'independent_checker',
  },
  // 下面两种身份不能看到任何人事办理入口。
  {
    barred: [...work, '我的入职'],
    id: 'SMK-07',
    must: [],
    name: '无人事权限的同事',
    user: 'reviewer_plain',
  },
  {
    barred: [...work, '我的待办'],
    id: 'SMK-08',
    must: ['我的入职'],
    name: '待入职员工',
  },
  // 以下五种是预览造数补充的样本。两名在职员工只有账号，没有任何入口。
  {
    barred: [...work, '我的待办', '我的入职'],
    id: 'SMK-09',
    must: [],
    name: '普通在职员工',
    user: 'sample_employee',
  },
  {
    barred: [...work, '我的待办', '我的入职'],
    id: 'SMK-10',
    must: [],
    name: '二店员工',
    user: 'sample_second',
  },
  // 只有查看权的店长没有入职入口，也没有待办。
  {
    barred: ['员工入职', '员工异动', '员工离职', '资料权限', '我的待办'],
    id: 'SMK-11',
    must: ['花名册'],
    name: '纯店长',
    user: 'sample_store',
  },
  // 只管到岗的人看不到花名册。
  {
    barred: ['花名册', '员工异动', '员工离职', '资料权限'],
    id: 'SMK-12',
    must: ['员工入职'],
    name: '只管到岗的人',
    user: 'sample_arrival',
  },
  // 两个角色的入口都有，数据范围由 ISO-16 核对。
  {
    barred: ['员工异动', '员工离职', '资料权限'],
    id: 'SMK-13',
    must: ['花名册', '员工入职'],
    name: '双角色的人',
    user: 'sample_dual',
  },
];

// 展开多级菜单，只取显示名。
function titles(rows: Menu[] = []): string[] {
  return rows.flatMap((row) => [
    row.meta?.title ?? '',
    ...titles(row.children),
  ]);
}

test('冒烟 SMK-01 没登录时打开花名册会回到登录页', async ({ page }) => {
  const { origin } = await preview();
  await page.goto(`${origin}/#/app/personnel`);
  await expect(page).toHaveURL(/\/auth\/login/);
  await expect(page.locator('input[type=password]')).toBeVisible();
  await quiet(page, [people]);
});

test('冒烟 SMK-02 没登录时调接口都被拒', async ({ request }) => {
  const { origin } = await preview();
  const root = `${origin}/admin/v1/`;
  const me = await request.get(`${root}me`, { maxRedirects: 0 });
  expect(me.status()).toBe(401);
  // 正文都能通过格式检查，所以只能因为没登录被拒。
  for (const [path, data] of [
    ['enterprise-personnel-daily/list', { page: 1, size: 20 }],
    ['enterprise-personnel/approvals/desk', { tab: 'pending' }],
    ['my-entry/read', { caseId: '1' }],
  ] as const) {
    const reply = await request.post(root + path, { data, maxRedirects: 0 });
    answered({ body: undefined, path, status: reply.status() }, [401]);
  }
});

// 菜单里能打开的页面，只作分组的不算。
function leaves(rows: Menu[] = []): string[] {
  return rows.flatMap((row) =>
    row.children?.length ? leaves(row.children) : [row.path ?? ''],
  );
}

// 不该有的入口，按页面地址、原名称和新名称都查不到。
async function absent(page: Page, drawn: Drawn[], barred: string[]) {
  const top = page.getByRole('banner');
  for (const title of barred) {
    const { name, path } = places[title] as Drawn;
    const found = drawn.filter(
      (entry) => entry.path === path || [name, title].includes(entry.name),
    );
    expect(found, `${title}不该有入口`).toEqual([]);
    await expect(top.getByText(title, { exact: true })).toHaveCount(0);
  }
}

// 外框画出来的入口不多也不少。待办里的事项标签同名，不在外框里，不算入口。
async function entrances(page: Page, issued: string[], barred: string[]) {
  await expect(page.getByRole('banner')).toBeVisible();
  const desk = issued.some((path) => path.startsWith('/app/workbench'));
  if (desk) await expect(page.getByTestId('main-nav')).toBeVisible();
  const landing = new URL(page.url()).hash.slice(1);
  const drawn = await drawnEntries(page);
  await absent(page, drawn, barred);
  const paths = drawn.map((entry) => entry.path);
  // 工作台换成人事三页的人，授权范围另有一页，其他人没有。
  const split = issued.includes('/app/workbench/pending');
  expect(paths.includes(scopes)).toBe(split);
  const known = new Set([scopes, ...issued, ...summaries]);
  expect(paths.filter((path) => !known.has(path))).toEqual([]);
  // 没有工作台的人，登录后直接到自己那一页。要选账套时系统自动打开账套页，不给入口。
  const reached = new Set(desk ? paths : [...paths, landing, '/app/books']);
  expect(issued.filter((path) => !reached.has(path))).toEqual([]);
  return drawn;
}

// 菜单取页面实际收到的那一份，不另发请求。
for (const role of roles) {
  test(`冒烟 ${role.id} ${role.name}登录后的菜单`, async ({ page }) => {
    const session = await signIn(page, role.user ?? (await applicant()));
    const replies = await session.received();
    const menu = replies.findLast((reply) => reply.path === 'routes');
    expect(menu?.status, '没有收到菜单').toBe(200);
    const shown = titles((menu?.body as { items?: Menu[] }).items);
    expect(shown).toEqual(expect.arrayContaining(role.must));
    expect(shown.filter((title) => role.barred.includes(title))).toEqual([]);
    // 菜单没下发但外框仍画出来，或者下发了却走不到，同样算失败。
    const issued = leaves((menu?.body as { items?: Menu[] }).items);
    const wide = await entrances(page, issued, role.barred);
    // 飞书里打开时是手机宽度，入口换到底部，内容要一样。
    await page.setViewportSize({ height: 844, width: 390 });
    expect(await entrances(page, issued, role.barred)).toEqual(wide);
    if (wide.length > 0) {
      const box = await page.getByTestId('main-nav').boundingBox();
      expect((box?.y ?? 0) + (box?.height ?? 0)).toBe(844);
    }
  });
}

// 表格把单元格压成一行时，排在后面的按钮会被截掉，点不到。异动没有虚构单据，由单测核对。
for (const [n, path] of [
  ['14', 'personnel/entry'],
  ['15', 'personnel/exit'],
] as const)
  test(`冒烟 SMK-${n} ${path} 每个办理按钮都完整露出`, async ({ page }) => {
    await page.setViewportSize({ height: 900, width: 1440 });
    const session = await signIn(page, 'unified_member');
    await session.visit(path);
    const buttons = page.locator('.vxe-table--body-wrapper td button:visible');
    await expect(buttons.first()).toBeVisible({ timeout: 20_000 });
    // 与所在单元格比较边界，超出就是被截掉。
    const cut = await buttons.evaluateAll((items) =>
      items
        .filter((item) => {
          const cell = item.closest('.vxe-cell')?.getBoundingClientRect();
          const box = item.getBoundingClientRect();
          return (
            !cell || box.right > cell.right + 1 || box.bottom > cell.bottom + 1
          );
        })
        .map((item) => item.textContent?.trim()),
    );
    expect(cut).toEqual([]);
  });

// 菜单图标原来要向公开的图标服务取图，员工的浏览器会因此访问第三方。
test('冒烟 SMK-16 页面不向本站以外的地址发请求', async ({ page }) => {
  const { origin } = await preview();
  const outside = new Set<string>();
  // 只记录网页地址，内嵌图片和本地文件不算。
  page.on('request', (item) => {
    const at = new URL(item.url());
    if (at.protocol.startsWith('http') && at.origin !== origin)
      outside.add(at.host);
  });
  const session = await signIn(page, 'unified_member');
  await session.visit('personnel/entry');
  await expect(page.locator('.vxe-table--body-wrapper td').first()).toBeVisible(
    { timeout: 20_000 },
  );
  expect([...outside]).toEqual([]);
});
