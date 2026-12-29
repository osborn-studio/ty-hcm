// 真实导航读取与选账请求适配，替换最底层传输。
import { expect, it, vi } from 'vitest';

import { requestApi } from '../../transport/rest/request-api';
import { hasRosterRoutes } from '../../views/app/personnel/roster-access';
import { loadGrantedRoutes } from '../access-policy';
import { personnelPage } from '../personnel-page';

// 只记录合成请求的头。
const request = vi.hoisted(() => vi.fn());
vi.mock('../../transport/rest/request-client', () => ({
  RequestClient: { getInstance: () => ({ request }) },
}));

// 只向菜单接口声明版本，避免污染其他业务。
it('菜单使用唯一的第三版请求头', async () => {
  for (const path of ['admin/v1/routes', 'admin/v1/users']) {
    await requestApi({ path, method: 'GET', body: null });
  }
  const headers = request.mock.calls.map((row) => row[1].headers ?? {});
  expect(headers).toEqual([{ 'X-Hcm-Personnel-Entry': '3' }, {}]);
});

// 花名册详情由抽屉打开，第三版仅下发一条花名册。
it('保留获准的第三版分组和业务页，不补出未授权项', async () => {
  const children = ['', '/entry', '/move', '/exit'].map((suffix) => ({
    path: `/app/personnel${suffix}`,
    component: `/app/personnel${suffix}/index`,
  }));
  const items = [{ path: '/app/relations', children }];
  const actual = await loadGrantedRoutes(async () => ({ items }));
  expect(actual).toEqual(items);
  expect(hasRosterRoutes(actual)).toBe(true);
  // 单独的旧入口和缺少名册的分组都不能开放名单。
  expect(children).toHaveLength(4);
  expect(hasRosterRoutes(children.slice(0, 1))).toBe(false);
  expect(
    hasRosterRoutes([{ path: '/app/relations', children: children.slice(1) }]),
  ).toBe(false);
});

// 菜单路径保持不变，仅把组件定位到计划里的真实文件。
it.each(['entry', 'move', 'exit'])('映射独立目录 %s', (name) => {
  expect(personnelPage(`/app/personnel/${name}/index`)).toBe(
    `/app/personnel-${name}/index`,
  );
  expect(personnelPage('/app/roles/personnel-fields/index')).toBe(
    '/app/roles/personnel-fields/index',
  );
});
