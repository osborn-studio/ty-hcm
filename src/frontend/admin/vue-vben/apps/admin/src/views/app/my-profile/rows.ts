// 一份工作的显示顺序，没有登记的项目整行不显示。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { $t } from '@vben/locales';

type Profile = PersonnelResult<PersonnelGroups['self']['ReadMyProfile']>;
export type ProfileJob = NonNullable<Profile['jobs']>[number];

// 逐项列出字段，接口以后新增内容时不会自动出现在页面上。
export function jobRows(job: ProfileJob) {
  const rows = [
    { key: 'staffNo', value: job.staffNo },
    { key: 'department', value: job.department },
    { key: 'store', value: job.store },
    { key: 'position', value: job.position },
    { key: 'supervisor', value: job.supervisor },
    { key: 'relation', value: job.relation },
    { key: 'status', value: job.status },
    { key: 'hiredOn', value: job.hiredOn },
  ];
  // 名称与字段同名，按固定顺序逐行显示。
  return rows
    .filter((row) => row.value)
    .map((row) => ({ ...row, label: $t(`myProfile.${row.key}`) }));
}
