// 工作台每次请求携带本页代次。切账、隐藏、退出和新请求使旧响应失效。
import type {
  RuleChange,
  WorkAction,
  WorkDesk,
  WorkDetail,
  WorkForm,
  WorkItem,
  WorkPreview,
  WorkReceipt,
  WorkRules,
  WorkTrace,
} from '#/api/composables/enterprise-workflow';

import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  shallowRef,
  toRaw,
} from 'vue';

import { workflow } from '#/api/composables/enterprise-workflow';
import { createBookFence } from '#/store/book-selection';

import { decimal } from '../workbench/state';
import { download, lookup, request } from './requests';

// 一次工作台挂载只服务一个账号和一个账套。
export function useWork(bookId: string, denied?: (id?: string) => void) {
  const state = workState();
  const gate = useGate(state, denied);
  const list = listActions(state, gate, bookId);
  const writing = writeActions(state, gate, list);
  const checking = inspectActions(state, gate);
  bindWindow(list.reload, gate.stop);
  return { ...state, ...list, ...writing, ...checking };
}

// 不使用持久化缓存存放原单、材料和人员名单。
function workState() {
  return {
    desk: shallowRef<WorkDesk>(),
    busy: ref(false),
    issue: ref(''),
    tab: ref('all'),
    page: ref(1),
    detail: shallowRef<WorkDetail>(),
    rules: shallowRef<WorkRules>(),
    events: shallowRef<WorkTrace[]>(),
    preview: shallowRef<WorkPreview>(),
    pending: shallowRef<WorkAction>(),
    receipt: shallowRef<WorkReceipt>(),
    prior: shallowRef<WorkForm>(),
    editing: ref<WorkForm>(),
    reason: ref(''),
    key: ref(''),
    retryRule: shallowRef<RuleChange>(),
    conflict: shallowRef<WorkDetail>(),
  };
}
type State = ReturnType<typeof workState>;
type Gate = ReturnType<typeof useGate>;
type Lists = ReturnType<typeof listActions>;

// 关闭侧栏时保留本人清单。
function close(s: State) {
  s.detail.value = undefined;
  s.rules.value = undefined;
  s.events.value = undefined;
  s.preview.value = undefined;
  s.pending.value = undefined;
  s.prior.value = undefined;
  s.editing.value = undefined;
  s.conflict.value = undefined;
  s.reason.value = '';
  s.retryRule.value = undefined;
  s.issue.value = '';
  s.key.value = '';
}

// 请求失败时清除无权明细。未知写结果保留原请求号。
function rejected(s: State, error: unknown, write: boolean) {
  const code = Number((error as { code?: number })?.code);
  if ([401, 403].includes(code)) {
    close(s);
    s.desk.value = undefined;
    s.receipt.value = undefined;
    s.issue.value = 'changed';
    return;
  }
  if (code === 409) {
    s.preview.value = undefined;
    s.issue.value = 'changed';
    return;
  }
  s.issue.value = write && (!code || code >= 500) ? 'unknown' : 'failed';
}

// 始终在当前票据有效时才提交响应。
function useGate(s: State, denied?: (id?: string) => void) {
  const fence = createBookFence();
  function stop() {
    fence.invalidate();
    close(s);
    s.desk.value = undefined;
    s.receipt.value = undefined;
    s.busy.value = false;
  }
  async function run<T>(
    fetch: () => Promise<T>,
    commit: (v: T) => void,
    write = false,
    id?: string,
  ) {
    if (s.busy.value) return;
    const ticket = fence.capture();
    s.busy.value = true;
    s.issue.value = '';
    try {
      const value = await fetch();
      if (fence.current(ticket)) commit(value);
    } catch (error) {
      if (!fence.current(ticket)) return;
      const code = Number((error as { code?: number })?.code);
      if (code === 403 || (id && code === 404)) {
        stop();
        s.tab.value = 'all';
        s.issue.value = 'changed';
        denied?.(id);
      } else rejected(s, error, write);
    } finally {
      if (fence.current(ticket)) s.busy.value = false;
    }
  }
  return { run, stop };
}

// 切换筛选或翻页时按同一授权快照重新查询。
function listActions(s: State, g: Gate, bookId: string) {
  async function list(tab = 'all', page = 1) {
    if (s.busy.value) return;
    close(s);
    const snapshot = page > 1 ? s.desk.value?.snapshot : undefined;
    s.desk.value = undefined;
    await g.run(
      () => workflow.WorkflowDesk({ tab, page, pageSize: 10, snapshot }),
      (v) => {
        if (v.bookId !== bookId) {
          g.stop();
          s.issue.value = 'changed';
          return;
        }
        // 只读取服务端待办数，协议允许省略零，拒绝显式非法值。
        if (
          (v.pending !== undefined && !decimal(v.pending)) ||
          (v.items !== undefined && !Array.isArray(v.items))
        )
          throw new Error('流程待办数据异常');
        s.desk.value = v;
        s.page.value = page;
        s.tab.value = tab;
      },
    );
  }
  function reload() {
    if (s.busy.value && !s.desk.value) return;
    g.stop();
    void list(s.tab.value);
  }
  async function open(row: Partial<WorkItem>) {
    if (s.busy.value) return;
    close(s);
    await g.run(
      () => workflow.WorkflowDetail(lookup(row)),
      (v) => {
        if (!row.caseId || row.caseId !== v.item?.caseId)
          throw new Error('详情不一致');
        s.detail.value = v;
      },
      false,
      row.caseId,
    );
  }
  return { list, reload, open, closePanel: () => close(s) };
}

// 对需要说明的动作先校验原因，再预览，不提前写库。
function checkAction(s: State, g: Gate, action: string) {
  const item = s.detail.value?.item;
  if (!item?.actions?.includes(action) || s.busy.value) return;
  if (
    ['EXCEPTION_RETURN', 'RETURN', 'TERMINATE'].includes(action) &&
    !s.reason.value.trim()
  ) {
    s.issue.value = 'reasonRequired';
    return;
  }
  const q = request(action, item, s.reason.value.trim());
  s.preview.value = undefined;
  return g.run(
    () => workflow.WorkflowPreview(q),
    (p) => {
      s.preview.value = p;
      s.pending.value = { ...q, proof: p.proof };
    },
  );
}

// 草稿冲突只读取最新可见版本，不能替用户覆盖。
async function compare(s: State, g: Gate, q: WorkAction) {
  if (!q.caseId || q.action !== 'SAVE' || s.issue.value !== 'changed') return;
  await g.run(
    () => workflow.WorkflowDetail(lookup({ caseId: q.caseId })),
    (v) => {
      s.conflict.value = v;
      s.issue.value = 'conflict';
    },
  );
}

// 确认只能使用最后一次预览的请求。写入成功后回读列表和当前修订。
function writeActions(s: State, g: Gate, l: Lists) {
  async function send(q?: WorkAction) {
    if (!q || s.busy.value) return;
    s.pending.value = q;
    let result: undefined | WorkReceipt;
    await g.run(
      () => workflow.WorkflowChange(q),
      (v) => {
        result = v;
      },
      true,
    );
    if (!result) return compare(s, g, q);
    s.receipt.value = result;
    await l.list(s.tab.value);
    if (s.desk.value && result.caseId) await l.open({ caseId: result.caseId });
  }
  function save() {
    if (!s.editing.value || s.conflict.value) return;
    const data = structuredClone(toRaw(s.editing.value));
    return send(request('SAVE', s.detail.value?.item, '', data));
  }
  return { send, save, check: (action: string) => checkAction(s, g, action) };
}

// 附件和轨迹每次由服务器单独复核；原始内容不写入持久化缓存。
function inspectActions(s: State, g: Gate) {
  const query = () => lookup(s.detail.value?.item ?? {}, s.key.value.trim());
  function configure() {
    close(s);
    return g.run(
      () => workflow.WorkflowRules({}),
      (v) => {
        s.rules.value = v;
      },
    );
  }
  async function publish(q: RuleChange) {
    s.retryRule.value = q;
    let saved = false;
    await g.run(
      () => workflow.WorkflowSaveRule(q),
      () => {
        saved = true;
      },
      true,
    );
    if (saved) await configure();
  }
  return {
    configure,
    publish,
    file: () => g.run(() => workflow.WorkflowFile(query()), download),
    trace: () =>
      g.run(
        () => workflow.WorkflowEvents(query()),
        (v) => {
          s.events.value = v.items ?? [];
        },
      ),
    previous: (row: WorkItem) =>
      g.run(
        () => workflow.WorkflowDetail(lookup(row)),
        (v) => {
          s.prior.value = v.form;
        },
      ),
  };
}

// 窗口切换、路由缓存和销毁均撤下敏感字段。
function bindWindow(reload: () => void, stop: () => void) {
  let active = false;
  function activate() {
    if (!active) {
      active = true;
      reload();
    }
  }
  function deactivate() {
    active = false;
    stop();
  }
  function focus() {
    if (active) reload();
  }
  function visibility() {
    if (document.hidden) stop();
    else focus();
  }
  onMounted(() => {
    window.addEventListener('focus', focus);
    document.addEventListener('visibilitychange', visibility);
    activate();
  });
  onActivated(activate);
  onDeactivated(deactivate);
  onBeforeUnmount(() => {
    deactivate();
    window.removeEventListener('focus', focus);
    document.removeEventListener('visibilitychange', visibility);
  });
}
