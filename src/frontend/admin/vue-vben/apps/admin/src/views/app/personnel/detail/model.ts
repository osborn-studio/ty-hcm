// 详情按查看日和选中公司重新取值，字段缺失时不生成标题或占位。
import type { DailyRow } from '../roster-daily';

import { shallowRef } from 'vue';

import { dailySession, screenValue } from '../roster-daily';

const person = ['name', 'phone', 'identity.type', 'identity.number']; // 自然人资料
const employment = ['relation', 'date', 'probationEnd', 'payGroup', 'status']; // 当前公司工作
const card = ['bank.name', 'bank.number', 'bank.holder']; // 共用工资卡
const labels: Record<string, string> = {
  'identity.type': 'identityType', // 证件类型
  'identity.number': 'identityNumber', // 证件号码
  'bank.name': 'bankName', // 开户银行
  'bank.number': 'bankNumber', // 银行卡号
  'bank.holder': 'bankHolder', // 持卡人
};

// 金额保留原始小数位与前缀，不转成浮点数。
export function salaryText(amount: string) {
  const [integer = '', fraction] = amount.split('.');
  const grouped = integer.replaceAll(/\B(?=(\d{3})+(?!\d))/g, ',');
  return fraction === undefined ? grouped : grouped + '.' + fraction;
}

// 明文与名称不同来源，只接收服务端允许的内容。
function cells(row: DailyRow, keys: string[], unset: string) {
  return keys.flatMap((key) => {
    const value =
      key === 'salary' && row.salary
        ? salaryText(row.salary)
        : screenValue(row, key, unset);
    return value ? [{ label: labels[key] ?? key, value }] : [];
  });
}

// 多家公司时个人信息和工资卡显示一次，任职与工资跟随页签。
export function detailGroups(row: DailyRow, unset: string) {
  if (Object.keys(row.companies ?? {}).length > 1) {
    return {
      basic: cells(row, [...person, ...card], unset),
      pay: [],
      job: cells(
        row,
        [
          'staffNo',
          'oldStaffNo',
          'status',
          'relation',
          'date',
          'payGroup',
          'probationEnd',
          'salary',
        ],
        unset,
      ),
    };
  }
  return {
    basic: cells(
      row,
      [...person, 'company', ...employment, 'oldStaffNo'],
      unset,
    ),
    pay: cells(row, ['salary', ...card], unset),
    job: [],
  };
}

// 正文规定转正只在试用期显示，日期不改变原状态。
export function isProbation(row: DailyRow) {
  return ['PROBATION', '试用期'].includes(row.fields?.status ?? '');
}

// 历史记录和离职工作只读，除此以外只读取后端操作清单。
export function writable(row: DailyRow, today: boolean) {
  return today && !['EXITED', '已离职'].includes(row.fields?.status ?? '');
}

// 多个异动动作合并成一个按钮，由办理页提供实际可选类型。
export function detailActions(row: DailyRow, today: boolean) {
  if (!writable(row, today)) return [];
  const allowed = row.actions ?? [];
  const moves = [
    'promote',
    'relation_change',
    'pay_change',
    'transfer',
    'secondment',
  ];
  const actions = [];
  if (allowed.includes('exit')) actions.push('exit' as const);
  if (moves.some((key) => allowed.includes(key))) actions.push('move' as const);
  if (isProbation(row) && allowed.includes('regularize'))
    actions.push('regularize' as const);
  return actions;
}

// 切换、关闭、失权立即释放原公司和画布，不缓存详情。
export function detailReader(close: () => void) {
  const row = shallowRef<DailyRow>();
  const session = dailySession();
  // 先销毁显示中的资料再发新请求。
  function clear() {
    session.clear();
    close();
    row.value = undefined;
  }
  // 同一时刻只接受最后一次读取。
  async function load(read: () => Promise<DailyRow>) {
    clear();
    const current = session.start();
    const next = await read();
    if (current()) row.value = next;
  }
  return { row, load, clear };
}
