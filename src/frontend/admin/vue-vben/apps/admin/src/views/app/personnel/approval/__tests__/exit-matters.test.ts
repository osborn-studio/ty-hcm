// 图 23、45、48。审批标题、筛选和路由均指向同一张离职申请。
import { expect, it } from 'vitest';

import en from '../../../../../locales/langs/en-US/personnelDesk.json';
import zh from '../../../../../locales/langs/zh-CN/personnelDesk.json';
import { deskQuery } from '../desk';
import { panels, registration, specificMatter } from '../registry';

// 工作台类型仍是离职，由本次单据类型区分更正与原申请。
it.each([
  ['RESCHEDULE_EXIT', '改离职日期', 'Change departure date'],
  ['CANCEL_EXIT', '取消离职', 'Cancel departure'],
  ['RESTORE_EXIT', '离职日期延后', 'Postpone departure'],
  ['REVOKE_EXIT', '撤销离职', 'Reverse departure'],
] as const)('%s 按本次事项显示并提交筛选', (documentKind, title, english) => {
  const item = panels.find((entry) => entry.key === documentKind);
  const row = { kind: 'EXIT', documentKind, title: '员工离职' };
  expect(specificMatter(row)).toBe(documentKind);
  expect(specificMatter({ kind: documentKind })).toBe(documentKind);
  expect(specificMatter({ title })).toBe(documentKind);
  expect(registration(row)?.key).toBe(documentKind);
  expect(item?.title).toBe(title);
  expect(zh[documentKind]).toBe(title);
  expect(en[documentKind]).toBe(english);
  expect(registration(row)?.route).toBe('PersonnelExit');
  expect(item?.panel).toBe(registration(row)?.panel);
  const criteria = { matter: item?.title };
  const query = deskQuery('pending', criteria, { page: 1, pageSize: 20 });
  expect(query.matter).toBe(title);
});

// 原单与其他业务不因同名字段误用更正面板。
it('离职原单保留原入口，不从其他业务的扩展字段推断更正', () => {
  const original = { kind: 'EXIT', documentKind: 'EXIT' };
  expect(specificMatter(original)).toBeUndefined();
  expect(registration(original)?.key).toBe('EXIT');
  expect(
    specificMatter({ kind: 'ENTRY', documentKind: 'REVOKE_EXIT' }),
  ).toBeUndefined();
});

// 撤销与延期共用更正路由，受阻处置类型不能替代本次申请的标题。
it('受阻的已离职更正以实际办理方向区分撤销和日期延后', () => {
  const original = { kind: 'RESTORE_EXIT', documentKind: 'CORRECT_EXIT' };
  expect(specificMatter({ ...original, title: '撤销离职' })).toBe(
    'REVOKE_EXIT',
  );
  expect(specificMatter({ ...original, title: '离职日期延后' })).toBe(
    'RESTORE_EXIT',
  );
  expect(
    specificMatter({ kind: 'RESTORE_EXIT', documentKind: 'REVOKE_EXIT' }),
  ).toBe('REVOKE_EXIT');
});
