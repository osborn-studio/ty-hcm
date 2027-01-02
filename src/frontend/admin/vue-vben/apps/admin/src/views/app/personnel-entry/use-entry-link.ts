// 地址带来的入口：顶栏「新建」带 kind=new，今日页带单号和动作。
import type { LocationQuery } from 'vue-router';

import type { EntryRow } from './list';

import { getCurrentInstance, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { actionKey } from './list';

interface Port {
  actions: (row: EntryRow) => string[]; // 这一行现在能办的动作
  allowed: () => boolean; // 现在能不能发起
  open: (action: string, row?: EntryRow) => void; // 打开对应的面板
  reload: () => void; // 重新读清单
}
interface Wanted {
  action: string; // 想办的动作
  caseId?: string; // 发起时没有单号
}
const name = 'PersonnelEntry';

// 只认这两种入口，再入职仍由花名册那一条处理。
function wantedFrom({ action, caseId, kind }: LocationQuery) {
  if (kind === 'new') return { action: 'issue' };
  if (typeof caseId !== 'string' || !caseId) return;
  return { action: actionKey(String(action ?? 'VIEW')), caseId };
}

// 动作还在就直接办，不在就只看。「核对结果」只是刷新清单，也改为查看。
function pick(actions: string[], wanted: string) {
  if (wanted !== 'QUERY' && actions.includes(wanted)) return wanted;
  return actions.includes('VIEW') ? 'VIEW' : undefined;
}

// 外壳按完整地址各留一份页面，正在离开的旧页面也会收到地址变化。
function pageOwner(route: { fullPath: string }) {
  const key = getCurrentInstance()?.vnode.key;
  return () => typeof key !== 'string' || key === route.fullPath;
}

export function useEntryLink(port: Port) {
  const route = useRoute();
  const router = useRouter();
  const ours = pageOwner(route);
  let wanted: undefined | Wanted; // 地址里的入口，用过就清掉
  let read = false; // 是否已经读到过清单和权限

  // 每次读到清单后调用。必须命中刚读到的行，没有就停在清单。
  function arrive(rows: EntryRow[]) {
    const now = wanted;
    wanted = undefined;
    read = true;
    if (!now || !ours()) return;
    if (!now.caseId) return port.allowed() ? port.open('issue') : undefined;
    const row = rows.find((item) => item.caseId === now.caseId);
    const action = row && pick(port.actions(row), now.action);
    if (action) port.open(action, row);
  }

  // 面板都关掉后去掉参数，再点同一个入口才会有变化。
  function leave() {
    const { caseId, kind } = route.query;
    if (route.name === name && ours() && (caseId || kind === 'new'))
      void router.replace({ name });
  }

  // 第一次随清单一起处理。停在本页再点时，能发起就直接打开，单号要重新读清单。
  watch(
    [
      () => route.name,
      () => route.query.kind,
      () => route.query.caseId,
      () => route.query.action,
    ],
    () => {
      wanted =
        route.name === name && ours() ? wantedFrom(route.query) : undefined;
      if (!wanted || !read) return;
      if (!wanted.caseId && port.allowed()) arrive([]);
      else port.reload();
    },
    { immediate: true },
  );
  return { arrive, leave };
}
