// 缺项清单只整理已有校验的结果，不另定规则。
import { expect, it, vi } from 'vitest';

import { leftText, missingGroups } from './missing';

vi.mock('@vben/locales', () => import('../intake/__tests__/zh'));
vi.mock(
  '#/views/app/my-entry/shared',
  () => import('#/views/app/my-entry/shared/labels'),
);

// 校验给出的字段和材料按四组排列，组内顺序不变。
it('缺的内容按个人信息、联系方式、银行卡、照片分组', () => {
  const groups = missingGroups({
    fields: ['name', 'phone', 'identity.number', 'bank.number', 'ID_FRONT'],
    unchecked: [],
  });
  expect(groups.map(({ key, items }) => [key, items])).toEqual([
    ['personal', ['name', 'identity.number']],
    ['contact', ['phone']],
    ['bank', ['bank.number']],
    ['photos', ['ID_FRONT']],
  ]);
});

// 银行卡照片属于照片，不归到银行卡文字资料。
it('银行卡照片归在照片里', () => {
  const groups = missingGroups({ fields: ['BANK_CARD'], unchecked: [] });
  expect(groups).toEqual([{ key: 'photos', items: ['BANK_CARD'] }]);
});

// 当面核对还要打开原件、逐项核对、写说明。
it('当面核对把没看的原件、没核对的资料和没写的说明分开列', () => {
  const groups = missingGroups({
    fields: [],
    unopened: ['ID_FRONT'],
    unchecked: ['phone', 'name'],
    reason: true,
  });
  expect(groups).toEqual([
    { key: 'open', items: ['ID_FRONT'] },
    { key: 'check', items: ['phone', 'name'] },
    { key: 'reason', items: ['reason'] },
  ]);
});

// 办理失败的提示写清具体缺哪几项。
it('提示写出缺几项和每一项的名称', () => {
  const groups = missingGroups({
    fields: ['name', 'ID_FRONT'],
    unchecked: ['phone'],
  });
  expect(leftText(groups)).toBe(
    '还差 3 项：姓名；身份证人像面；还没请本人核对：手机号',
  );
  expect(leftText([])).toBe('');
});
