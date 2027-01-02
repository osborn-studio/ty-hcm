// 只替换传输，校验生成客户端的实际传参及失效回收。
import { effectScope, reactive } from 'vue';

import { expect, it, vi } from 'vitest';

import {
  clearPersonnel,
  observePersonnel,
  onPersonnelClear,
} from '../../../stores/personnel';
import { createApiClient } from '../../generated/hcm/admin/service/v1';
import { createPersonnelGroups, personnelPaging } from '../personnel-groups';

// 使用虚构数据和真实生成方法。
const unary = vi.fn();
const api = createPersonnelGroups(createApiClient({ unary } as never));

// 使用两种分页字段，查询和写入均不转换编号。
it('日名册、录入在职员工、权限矩阵按生成字段往返', async () => {
  const row = {
    staffNo: '0007',
    version: '9223372036854775807',
    salary: '4500.50',
  };
  unary.mockResolvedValue({ items: [row] });
  const result = await api.roster.ListDaily({
    ...personnelPaging({}, 'size'),
    search: row.staffNo,
  });
  // 同时核对传输体和响应中保留的编号。
  expect(result.items).toEqual([row]);
  expect(JSON.parse(unary.mock.calls.at(-1)?.[2])).toEqual({
    page: 1,
    size: 20,
    search: '0007',
  });
  await checkOpening(row.version);
});

// 同时检查在职录入和权限矩阵参数。
async function checkOpening(version: string) {
  await api.roster.DetailOpening({
    version,
    ...personnelPaging({ page: 2 }, 'size'),
  });
  expect(JSON.parse(unary.mock.calls.at(-1)?.[2]).version).toBe(version);
  await api.fields.ReadFieldMatrix({ companyKey: '0007' });
  expect(JSON.parse(unary.mock.calls.at(-1)?.[2])).toEqual({
    companyKey: '0007',
  });
}

// 所有分组均提供真实调用，不放演示返回。
it('办理、工作台和本人接口按业务提供', () => {
  expect(
    [
      api.entry.IssuePersonnelEntry,
      api.self.ReadMyEntry,
      api.verify.ViewEntryMaterial,
      api.arrival.ReportPersonnelArrival,
      // 异动、离职与审批使用不同分组。
      api.move.ListPersonnelMoves,
      api.exit.ListPersonnelExits,
      api.approval.PersonnelApprovalDesk,
      api.roster.ReviewOpening,
      api.fields.SetStewards,
    ].every((call) => typeof call === 'function'),
  ).toBe(true);
});

// 分页边界在发起前检查。
it('拒绝无界查询', () => {
  expect(personnelPaging({ page: 2, pageSize: 100 })).toEqual({
    page: 2,
    pageSize: 100,
  });
  // 不允许非正数、小数页码和超大页长。
  for (const paging of [
    { page: 0 },
    { pageSize: 101 },
    { page: 1.5 },
    { pageSize: 0 },
  ]) {
    expect(() => personnelPaging(paging)).toThrow();
  }
});

// 已失效的失败也不能清除新的账套。
it('切账后旧响应无效，新账套重新读取', async () => {
  const old = api.entry.ListPersonnelEntries({ page: 1, pageSize: 20 });
  clearPersonnel();
  await expect(old).rejects.toMatchObject({ name: 'AbortError' });
  unary.mockResolvedValueOnce({ snapshot: 'new' });
  await expect(
    api.entry.ListPersonnelEntries({ page: 1, pageSize: 20 }),
  ).resolves.toEqual({ snapshot: 'new' });
});

// 创建模拟页面的生命周期。
function fixture() {
  const access = reactive({
    accessToken: 'synthetic',
    isAccessChecked: true,
    accessRoutes: [{}],
    accessCodes: ['code'],
  });
  // 把清理函数绑定到模拟页面。
  const clear = vi.fn();
  const scope = effectScope();
  scope.run(() => {
    observePersonnel(access);
    onPersonnelClear(clear);
  });
  return { access, clear, scope };
}

// 释放挂载的抽屉和照片，卸载后无残余监听。
it('失权、退出和菜单变化同步清理，注销监听后不再触发', async () => {
  const { access, clear, scope } = fixture();
  unary.mockRejectedValueOnce({ code: 403 });
  await expect(
    api.fields.ReadFieldMatrix({ companyKey: 'A' }),
  ).rejects.toMatchObject({ code: 403 });
  expect(clear).toHaveBeenCalledOnce();
  // 撤下菜单和退出也应触发同步清理。
  access.accessRoutes = [];
  access.accessToken = '';
  expect(clear).toHaveBeenCalledTimes(3);
  scope.stop();
  clearPersonnel();
  expect(clear).toHaveBeenCalledTimes(3);
});

// 迟到的失败不能误清理新账套的页面。
it('旧权限错误晚到时不误清新页', async () => {
  unary.mockRejectedValueOnce({ code: 403 });
  const old = api.roster.ListDaily({ day: '2026-12-23', page: 1, size: 20 });
  clearPersonnel();
  const close = vi.fn();
  const stop = onPersonnelClear(close);
  await expect(old).rejects.toMatchObject({ name: 'AbortError' });
  expect(close).not.toHaveBeenCalled();
  stop();
});

// 单份本人材料拒绝由本人页复查原单，读单失权仍同步清场。
it('本人上传被拒后先核对单据权限，其他接口仍即时清场', async () => {
  const { clear, scope } = fixture();
  try {
    unary.mockRejectedValueOnce({ code: 403 });
    await expect(
      api.self.UploadMyEntryPhoto({ phase: 'BEGIN' }),
    ).rejects.toMatchObject({ code: 403 });
    expect(clear).not.toHaveBeenCalled();
    unary.mockRejectedValueOnce({ code: 403 });
    await expect(api.self.ReadMyEntry({ caseId: '01' })).rejects.toMatchObject({
      code: 403,
    });
    expect(clear).toHaveBeenCalledOnce();
  } finally {
    scope.stop();
  }
});

// 本人资料没有任何可指定他人的条件，传输层也不带查询和正文。
it('本人资料只发固定地址', async () => {
  unary.mockResolvedValueOnce({ linked: false });
  await expect(api.self.ReadMyProfile({})).resolves.toEqual({ linked: false });
  const [path, method, body] = unary.mock.calls.at(-1) ?? [];
  expect([path, method, body]).toEqual([
    '/admin/v1/hcm/my-profile',
    'GET',
    null,
  ]);
});
