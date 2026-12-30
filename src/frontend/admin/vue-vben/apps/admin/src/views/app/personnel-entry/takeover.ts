import type { EntryRow } from './list';

// 按目标入职单的修订、版本和审批代次读取接手人。
import type { PersonnelGroups } from '#/api';

import { reactive } from 'vue';

import { personnelPaging } from '#/api';

type List = PersonnelGroups['approval']['ListReassignmentCandidates'];
interface Member {
  disabled?: boolean; // 同名同店且没有其他可辨认信息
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

// 仅以获权业务名称区分候选，不能用内部成员号或返回顺序猜选。
function distinguish(items: Member[]) {
  const names = new Map<string, Set<number>>();
  for (const item of items) {
    const key = item.label.trim();
    if (!names.has(key)) names.set(key, new Set());
    names.get(key)?.add(item.value);
  }
  // 翻页时回看前页相同名称，避免已选项仍能错误提交。
  for (const item of items)
    item.disabled = (names.get(item.label.trim())?.size ?? 0) > 1;
}

// 只使用获权展示名和门店，不能用内部编号替换缺失的姓名。
function appendCandidates(items: Member[], result: Awaited<ReturnType<List>>) {
  for (const { memberId, name, storeName } of result.items ?? []) {
    if (memberId && name)
      items.push({
        value: memberId,
        label: [name, storeName].filter(Boolean).join(' · '),
      });
  }
  distinguish(items);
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
    appendCandidates(data.items, result);
    data.more = !!snapshot && page * 100 < Number(result.total);
    page++;
  }
  // 使用完整的已读候选逐次核验，防止续页后继续提交失效选项。
  const selectable = (id?: number) =>
    !data.loading && data.items.some((x) => x.value === id && !x.disabled);
  return { data, next, selectable };
}
