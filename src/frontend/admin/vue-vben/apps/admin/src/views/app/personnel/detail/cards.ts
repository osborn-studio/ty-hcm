// 详情按定稿分三块：任职、敏感资料、基本资料。只换位置，不增减获权内容。

// 证件、银行卡和工资放在一起，换公司时工资跟着选中的公司走。
const sensitive = new Set([
  'bankHolder',
  'bankName',
  'bankNumber',
  'identityNumber',
  'identityType',
  'salary',
]);
// 随公司变化的用工内容。
const work = new Set([
  'company',
  'date',
  'oldStaffNo',
  'payGroup',
  'probationEnd',
  'relation',
  'staffNo',
  'status',
]);

/** 把原来的三组内容分到三块，次序不变。没归类的都进基本资料，避免漏掉。 */
export function detailCards<T extends { label: string }>(groups: {
  basic: T[];
  job: T[];
  pay: T[];
}) {
  const all = [...groups.basic, ...groups.pay, ...groups.job];
  return {
    person: all.filter(
      (cell) => !sensitive.has(cell.label) && !work.has(cell.label),
    ),
    sensitive: all.filter((cell) => sensitive.has(cell.label)),
    work: all.filter((cell) => work.has(cell.label)),
  };
}
