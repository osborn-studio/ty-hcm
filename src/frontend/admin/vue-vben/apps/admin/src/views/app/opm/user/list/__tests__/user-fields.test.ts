// 目录候选以当前授权范围和真实编号为准，多选时不改原始草稿。
import { describe, expect, it } from 'vitest';

import {
  assignedOutsideOrg,
  linkOptions,
  validLogin,
  validPassword,
} from '../user-fields';

const roles = [
  { id: 4, name: '系统管理员', status: 'ON', protected: true },
  { id: 5, name: '店长', code: 'leader', status: 'ON' },
  { id: 6, name: '旧主管', status: 'OFF' },
  { id: 7, name: '状态未知' },
];
// 两个岗位分属不同的组织。
const positions = [
  { id: 21, name: '接待', status: 'ON', orgUnitId: 1 },
  { id: 22, name: '运营', status: 'ON', orgUnitId: 2 },
];

describe('用户抽屉', () => {
  // 角色名称、序号和总数均不参与准入。
  it('只可选择启用且未受保护的角色，选项使用数值编号', () => {
    expect(linkOptions(roles)).toEqual([
      { value: 5, label: '店长 · leader', disabled: false },
    ]);
  });
  it('修改姓名时仍能辨认原有停用角色和受保护角色', () => {
    const selected = [4, 6];
    const options = linkOptions(roles, selected);
    expect(options.filter((r) => r.disabled).map((r) => r.value)).toEqual(
      selected,
    );
    expect(linkOptions([], selected)).toEqual([]);
    expect(selected).toEqual([4, 6]);
  });
  // 切换组织后保留原选项交由用户处理，禁止无提示丢失原岗位。
  it('仅提供已选组织的岗位，能够识别失去所属组织的旧选择', () => {
    expect(linkOptions(positions, [], [])).toEqual([]);
    const offered = linkOptions(positions, [], [2]);
    expect(offered.map((r) => r.value)).toEqual([22]);
    expect(assignedOutsideOrg(positions, [21, 22], [1])).toBe(true);
    expect(assignedOutsideOrg(positions, [21, 22], [1, 2])).toBe(false);
    expect(assignedOutsideOrg([], [21], [])).toBe(false);
  });
  // 初始凭据与服务端均按字节计数，避免多字节字符超限。
  it('开户字段对齐平台的字节约束及空白限制', () => {
    expect(validLogin('甲'.repeat(42))).toBe(true);
    expect(validLogin('甲'.repeat(43))).toBe(false);
    expect(validLogin(' 空白')).toBe(false);
    expect(validPassword('人'.repeat(4))).toBe(true);
    expect(validPassword('人'.repeat(25))).toBe(false);
    expect(validPassword(' '.repeat(12))).toBe(false);
  });
});
