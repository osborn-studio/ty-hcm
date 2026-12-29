import type { Post, Values } from './issue';
import type { Choice } from './presentation';

// 入职办理目录只接受服务端给出的公司门店对与上级任职。
import type { PersonnelGroups, PersonnelResult } from '#/api';

type Reply = PersonnelResult<PersonnelGroups['entry']['ListEntryPosts']>;
type Scope = Partial<NonNullable<Reply['scopes']>[number]>;
type Manager = Partial<NonNullable<Post['managers']>[number]>;

// 保留同一门店在不同公司获权的实际关系。
export function directoryChoices(scopes: Scope[] = []) {
  const companies = new Map<string, Choice>();
  const stores = new Map<string, Choice>();
  for (const row of scopes) {
    const { company, companyName, store, storeName } = row;
    if (!company || !companyName || !store || !storeName) continue;
    companies.set(company, { label: companyName, value: company });
    stores.set(JSON.stringify([company, store]), {
      ...(row.editable ? { allowed: row.editable } : {}),
      value: store,
      label: storeName,
      company,
    });
  }
  return { companies: [...companies.values()], stores: [...stores.values()] };
}

// 一人多岗时按获准的任职键区分，不向页面暴露内部键。
export function managerChoices(items: Manager[] = []): Choice[] {
  return items.flatMap(({ key, name, positionName }) => {
    if (!key || !name) return [];
    return [
      {
        value: key,
        label: positionName ? `${name}（${positionName}）` : name,
      },
    ];
  });
}

// 选定范围前只提供候选范围都获准填写的项目，不合并不同门店的权限。
export function scopeFields(stores: Choice[], values: Values) {
  const { company, store } = values;
  const matches = stores.filter(
    (item) =>
      (!company || item.company === company) &&
      (!store || item.value === store),
  );
  const first = matches[0]?.allowed ?? [];
  return first.filter((field) =>
    matches.every((item) => item.allowed?.includes(field)),
  );
}
