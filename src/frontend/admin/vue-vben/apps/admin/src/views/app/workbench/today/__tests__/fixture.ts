// 页面测试共用：虚构回复、真实请求封装和中文词条。
import { vi } from 'vitest';

import os from '#/locales/langs/zh-CN/os.json';
import osToday from '#/locales/langs/zh-CN/osToday.json';
import personnel from '#/locales/langs/zh-CN/personnel.json';
import desk from '#/locales/langs/zh-CN/personnelDesk.json';

const read = () => vi.fn(); // 每个接口一个替身
export const client = {
  daily: read(),
  desk: read(),
  entry: read(),
  exit: read(),
  move: read(),
};
export const given = new Set<string>(); // 后端下发的页面

// 只替换传输，失权清场和代次核对用真实封装。
const transport: Record<string, object> = {
  enterprisePersonnel: { PersonnelApprovalDesk: client.desk },
  personnelDaily: { ListDaily: client.daily },
  personnelPages: {
    ListPersonnelEntries: client.entry,
    ListPersonnelExits: client.exit,
    ListPersonnelMoves: client.move,
  },
};
const { createPersonnelGroups } = await import(
  '#/api/composables/personnel-groups'
);
export const groups = createPersonnelGroups(
  new Proxy(transport, { get: (all, key) => all[String(key)] ?? {} }) as never,
);

const none = { items: [], total: '0', zone: 'Asia/Shanghai' }; // 读到了，没有事
const store = { positionName: '店员', storeName: '一店' }; // 虚构门店和岗位
export const rows = {
  approval: {
    ...none,
    items: [
      {
        ...store,
        actions: ['APPROVE', 'RETURN'],
        caseId: '18',
        effectiveOn: '2027-01-02',
        employeeName: '虚构乙',
        kind: 'ENTRY',
        requiredAction: '审批',
        title: '员工入职',
      },
    ],
    total: '1',
  },
  // 等员工、等核验且逾期、到岗各一件，另有一件已办完。
  entries: {
    items: [
      {
        ...store,
        actions: ['BY_HR', 'VIEW'],
        caseId: '13',
        effectiveOn: '2027-01-20',
        employeeName: '虚构甲',
        progress: '待填写',
        tab: '等员工',
        waiting: '员工本人',
      },
      {
        ...store,
        actions: ['VERIFY', 'VIEW'],
        caseId: '14',
        effectiveOn: '2026-12-30',
        employeeName: '虚构丙',
        progress: '待核验',
        tab: '等 HR 核验',
        waiting: '经办 HR',
      },
      {
        ...store,
        actions: ['MISMATCH', 'ARRIVED', 'VIEW'],
        caseId: '19',
        effectiveOn: '2027-01-02',
        employeeName: '虚构丁',
        progress: '待到岗',
        tab: '待到岗',
        waiting: '到岗确认人',
      },
      { caseId: '5', progress: '已入职', tab: '已入职' },
    ],
    total: '4',
  },
};

// 恢复成什么都没有的账号。
export function resetApi() {
  given.clear();
  for (const call of [client.desk, client.entry, client.move, client.exit])
    call.mockReset().mockResolvedValue(none);
  client.daily.mockReset().mockResolvedValue({ total: 0 });
}

// 用真实中文词条，直接核对页面上的话。
const words: Record<string, unknown> = {
  os,
  osToday,
  personnel,
  personnelDesk: desk,
};
function $t(key: string, values: Record<string, unknown> = {}) {
  let text: unknown = words;
  for (const part of key.split('.'))
    text = (text as Record<string, unknown> | undefined)?.[part];
  return String(text ?? key).replaceAll(/\{(\w+)\}/g, (_, name) =>
    String(values[name]),
  );
}
export const locales = {
  $t,
  i18n: { global: { locale: { value: 'zh-CN' } } },
  useI18n: () => ({ t: $t }),
};
