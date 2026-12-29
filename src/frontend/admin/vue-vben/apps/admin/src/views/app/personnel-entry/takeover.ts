import type { EntryRow } from './list';

// 按目标入职单的修订、版本和审批代次读取接手人。
import type { PersonnelGroups } from '#/api';

import { reactive } from 'vue';

import { personnelPaging } from '#/api';

type List = PersonnelGroups['approval']['ListReassignmentCandidates'];
interface Member {
  value: number; // 接手人
  label: string; // 姓名与门店
}

// 接手与预览使用同一原单定位。
function locationFor(row: EntryRow) {
  const { caseId, revisionNo, version: expectedVersion } = row;
  const base = {
    action: 'TAKEOVER',
    caseId,
    revisionNo,
    expectedVersion,
    generation: Number(row.generation ?? 0),
  };
  return base;
}

// 续页只读同一快照，候选不跨入职单保留。
export function takeover(row: EntryRow, list: List) {
  const data = reactive({ items: [] as Member[], more: false, loading: false });
  const base = locationFor(row);
  let page = 1;
  let snapshot: string | undefined;
  // 只保存有成员号且有姓名的获权对象。
  async function next() {
    const paging = personnelPaging({ page, pageSize: 100 });
    const result = await list({ ...base, ...paging, snapshot });
    snapshot = result.snapshot;
    for (const { memberId, name, storeName } of result.items ?? []) {
      if (memberId && name)
        data.items.push({
          value: memberId,
          label: [name, storeName].filter(Boolean).join(' · '),
        });
    }
    data.more = !!snapshot && page * 100 < Number(result.total);
    page++;
  }
  return { data, next };
}
