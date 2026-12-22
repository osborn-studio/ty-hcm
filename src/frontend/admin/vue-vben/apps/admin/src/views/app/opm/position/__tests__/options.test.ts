// 岗位类型须与 Holo Ent 枚举一致，尤其不能将 LEAD 写成 LEADER。
import { expect, it } from 'vitest';

import { placementRules, positionTypes } from '../options';

// 默认普通岗和领导岗均可直接提交，不再做编码翻译。
it('六种岗位按后端协议值提交', () => {
  expect(positionTypes.map((item) => item.value)).toEqual([
    'REGULAR',
    'MANAGER',
    'LEAD',
    'INTERN',
    'CONTRACT',
    'OTHER',
  ]);
  expect(positionTypes).toContainEqual({ label: '领导岗', value: 'LEAD' });
});

// 缺少组织候选时，编辑只能保留现有归属；新建仍要求选择组织。
it('组织隐藏不影响编辑其他字段，也不能创建无归属的岗位', () => {
  expect(placementRules(2, 0)).toEqual({ disabled: true, required: false });
  expect(placementRules(undefined, 0)).toEqual({
    disabled: true,
    required: true,
  });
  expect(placementRules(2, 1)).toEqual({ disabled: false, required: true });
});
