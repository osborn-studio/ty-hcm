// 核准根保护以服务端账套权限和完整组织候选为准。
import { expect, it } from 'vitest';

import {
  organizationAccess,
  organizationChange,
  rootLocked,
} from '../book-root';

// 编号故意不取 1。列表可能先返回下级，根也可能省略父编号。
const root = {
  code: 'HQ',
  id: 70,
  name: '集团',
  status: 'ON',
  type: 'COMPANY',
  version: '12',
};
const child = {
  code: 'A',
  id: 71,
  name: '一部',
  parentId: 70,
  status: 'ON',
  type: 'DEPARTMENT',
};
const tree = [child, root];
const write = ['directory:org:read', 'directory:org:write'];
const active = [...write, 'hcm:books:enabled'];

// 旧目录既可新建顶层组织，也允许对原节点进行普通修改。
it('纯目录不套用账套唯一根限制', () => {
  const access = organizationAccess(write, tree);
  expect(access.writable).toBe(true);
  expect(access.rootId).toBeUndefined();
  expect(rootLocked(access, root)).toBe(false);
  expect(
    organizationChange(access, {}, { name: '新公司' }, 'create')?.data,
  ).toEqual({ name: '新公司' });
  expect(
    organizationChange(access, root, { ...root, code: 'HQ2' }, 'edit')
      ?.updateMask,
  ).toEqual(['code']);
});

// 只按完整候选确认唯一生效根，不能凭搜索结果或第一条记录猜测。
it('新增时预选唯一启用根，空树、多根和停用根不能产生新顶层组织', () => {
  expect(organizationAccess(active, tree)).toMatchObject({
    rootId: 70,
    writable: true,
  });
  expect(organizationAccess(active, [{ ...root, parentId: 0 }]).rootId).toBe(
    70,
  );
  for (const rows of [
    [],
    [child],
    [root, { ...root, id: 1 }],
    [{ ...root, status: 'OFF' }],
  ]) {
    expect(organizationAccess(active, rows).writable).toBe(false);
  }
});

// 同一目录标识不能使账套用户自动获得维护权限。
it('只读子树与待选状态禁止新建和编辑', () => {
  for (const codes of [
    ['hcm:books:enabled', 'directory:org:read'],
    [...active, 'hcm:books:required'],
  ]) {
    const access = organizationAccess(codes, [{ ...child, parentId: 0 }]);
    expect(access.writable).toBe(false);
    expect(access.rootId).toBeUndefined();
    expect(organizationChange(access, {}, child, 'create')).toBeUndefined();
    expect(
      organizationChange(access, child, { ...child, name: '更名' }, 'edit'),
    ).toBeUndefined();
  }
});

// 篡改草稿父编号无法绕过原始根的字段保护。
it('根的共同名称可修改，父级、编码、状态和类型不进入提交字段或掩码', () => {
  const access = organizationAccess(active, tree);
  expect(rootLocked(access, root)).toBe(true);
  expect(rootLocked(access, child)).toBe(false);
  const draft = {
    ...root,
    code: 'Z',
    parentId: 71,
    status: 'OFF',
    type: 'OTHER',
  };
  expect(organizationChange(access, root, draft, 'keep')).toBeUndefined();
  expect(
    organizationChange(access, root, { ...draft, name: '集团新名' }, 'edit'),
  ).toEqual({
    id: 70,
    expectedVersion: '12',
    requestKey: 'edit',
    data: { name: '集团新名' },
    updateMask: ['name'],
  });
});

// 新建与编辑非根节点不得清空上级，其他字段仍按实际差异维护。
it('新增和编辑下级要有上级，正常下级字段仍可修改', () => {
  const access = organizationAccess(active, tree);
  expect(
    organizationChange(access, {}, { name: '未选上级' }, 'create'),
  ).toBeUndefined();
  expect(
    organizationChange(access, child, { ...child, parentId: 0 }, 'edit'),
  ).toBeUndefined();
  expect(
    organizationChange(access, {}, { name: '门店', parentId: 70 }, 'create')
      ?.data,
  ).toEqual({ name: '门店', parentId: 70 });
  expect(
    organizationChange(access, child, { ...child, code: 'B' }, 'edit')
      ?.updateMask,
  ).toEqual(['code']);
});
