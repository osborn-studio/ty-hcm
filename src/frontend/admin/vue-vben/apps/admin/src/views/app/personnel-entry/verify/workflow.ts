import type { Drafts, Evidence, Item, Original, View } from './decision';

// 核验抽屉只持有本次单据与本次授权读取的材料凭据。
import type { PersonnelGroups } from '#/api';

import { computed, ref, shallowRef, watch } from 'vue';

import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  usePersonnel,
} from '#/api';

import { materialSlot } from '../proxy/permissions';
import { classify, decide, proofSlots, summarize } from './decision';

type Verify = PersonnelGroups['verify'];
type Method = 'ResolveEntryDispute' | 'VerifyEntryItem';
type Request = {
  body: Parameters<Verify['ResolveEntryDispute']>[0] &
    Parameters<Verify['VerifyEntryItem']>[0];
  finish?: boolean; // 退回后无权再读核验页
  method: Method;
}; // 受理操作
type Receipt = Awaited<ReturnType<Verify['VerifyEntryItem']>>;
type Slot = ReturnType<typeof blank>;

// 归档、切换后不复用原单的凭据。
function blank() {
  return {
    view: shallowRef<View>(), // 本次投影
    seen: ref<Evidence>({}), // 当前版展示凭据
    draft: ref<Drafts>({}), // 未受理的选择
    saving: ref(false), // 等待新版本在页面上实际展示
    busy: ref(false), // 阻止重复点击
    returning: ref(false), // 整批退回待确认时只查详情
    pending: ref(false), // 未知结果只允许查询
    conflict: ref(false), // 版本变化需重新确认
    failure: ref(''), // 固定错误文案
    epoch: ref(0), // 区分不同的抽屉打开操作
  };
}

// 旧单据、旧版本一律拒绝继续操作。
function stale(): never {
  throw new DOMException('已切换单据', 'AbortError');
}

// 读件和回执都要在异步响应前后核对单据。
function guard(state: Slot, row: View) {
  return async <T>(use: () => Promise<T>) => {
    if (state.view.value !== row) stale();
    const reply = await use();
    if (state.view.value !== row) stale();
    return reply;
  };
}

// 回执只在服务端确认后交给核验逻辑。
function preview(state: Slot, verify: Verify, row: View, file: Original) {
  const { assetId, edition } = file;
  const key = materialSlot(file.category ?? '');
  const target = { caseId: row.target?.caseId, assetId, edition };
  const current = guard(state, row);
  return {
    key,
    assetId,
    edition,
    read: () => current(() => verify.ViewEntryMaterial(target)),
    shown: async (readKey: string) => {
      await current(() => verify.AckEntryMaterialView({ ...target, readKey }));
      if (state.view.value === row) state.seen.value[key] = readKey;
    },
  };
}

// 对照当前代次，保留未被他人处理且未被换版的选择。
function retained(state: Slot, row?: View) {
  const result: Drafts = {};
  const previous = state.view.value?.items ?? [];
  for (const field of classify(row?.items).editable) {
    const key = field.item ?? '';
    const old = previous.find((item) => item.item === key);
    result[key] =
      old && old.state === field.state && old.generation === field.generation
        ? (state.draft.value[key] ?? {})
        : {};
  }
  return result;
}

// 每次换版重新取得原件展示回执，禁止沿用上一版。
function replace(state: Slot, row?: View) {
  const files: Evidence = {};
  for (const file of row?.originals ?? [])
    files[materialSlot(file.category ?? '')] = '';
  state.draft.value = retained(state, row);
  state.view.value = row;
  state.seen.value = files;
  state.returning.value = false;
  state.pending.value = false;
  state.conflict.value = false;
  state.failure.value = '';
}

// 只对当前单操作，关窗后迟到的成功或失败不更新界面。
function reset(state: Slot) {
  state.epoch.value++;
  state.busy.value = false;
  state.saving.value = false;
  replace(state);
}

// 首次加载和回查均按核验用途重新核权。
function reader(state: Slot, verify: Verify) {
  return async (caseId: string, purpose: 'DETAIL' | 'VERIFY' = 'VERIFY') => {
    const stamp = state.epoch.value;
    const row = await verify.ReadEntryVerification({
      caseId,
      purpose,
    });
    if (stamp !== state.epoch.value) stale();
    if (!row.target?.caseId || caseId !== row.target.caseId) {
      reset(state);
      throw Object.assign(new Error('PER_NOT_FOUND'), { code: 404 });
    }
    return row;
  };
}

type Read = ReturnType<typeof reader>;

// 读取期间锁住重复操作，失败使用白名单文案。
async function run(
  state: Slot,
  work: () => Promise<void>,
  silent: 'failed' | 'unknown' = 'unknown', // 读取没有结果要核对
) {
  const stamp = state.epoch.value;
  state.busy.value = true;
  state.failure.value = '';
  try {
    await work();
    return stamp === state.epoch.value;
  } catch (error) {
    if (stamp === state.epoch.value)
      state.failure.value = personnelMessage(error, silent);
    return false;
  } finally {
    if (stamp === state.epoch.value) state.busy.value = false;
  }
}

// 结果未知时不得把相同版本视为成功。
function refresh(state: Slot, read: Read) {
  return async (conflict = false, expected?: string) => {
    const old = state.view.value?.target;
    if (!old?.caseId) stale();
    const returning = state.returning.value && !conflict;
    const fresh = await read(old.caseId, returning ? 'DETAIL' : 'VERIFY');
    if (returning && fresh.stage === 'SUPPLEMENT') return replace(state, fresh);
    if (!conflict && !expected && fresh.target?.version === old.version) return;
    replace(state, fresh);
    state.conflict.value =
      conflict || !expected || fresh.target?.version !== expected;
  };
}
type Refresh = ReturnType<typeof refresh>;

// 幂等号仅对当前单据有效，失败后同内容重试沿用原号。
function sender(verify: Verify) {
  return personnelCommand<Request, Receipt>(
    ({ method, body, requestId }) => verify[method]({ ...body, requestId }),
    async () => ({ done: false }),
  );
}

// 版本冲突先重读，未知状态禁止重发。
async function writeFailure(
  state: Slot,
  error: unknown,
  reload: Refresh,
): Promise<never> {
  const code = personnelFailure(error);
  state.pending.value = code === 409 || code === 503 || code === 'network';
  if (code === 409) await reload(true);
  throw error;
}

// 不能用上一版读件凭据，下一项须在新版本真实显示后再送。
function writer(state: Slot, verify: Verify, reload: Refresh) {
  const commands = new WeakMap<View, ReturnType<typeof sender>>();
  return async (request: Request) => {
    const row = state.view.value;
    if (!row || state.pending.value || state.conflict.value || state.busy.value)
      return false;
    const send = commands.get(row) ?? sender(verify);
    commands.set(row, send);
    return run(state, async () => {
      const receipt = await send(request).catch((error) => {
        if (state.view.value !== row) stale();
        state.returning.value = Boolean(request.finish);
        return writeFailure(state, error, reload);
      });
      if (state.view.value !== row) stale();
      if (request.finish) return replace(state);
      state.pending.value = true;
      await reload(false, receipt.target?.version);
    });
  };
}

type Write = ReturnType<typeof writer>;

// 只等待本次受理的剩余项目，切换或草稿失效立即停止。
function waitForDisplay(state: Slot, ready: () => boolean) {
  if (ready()) return Promise.resolve(true);
  const stamp = state.epoch.value;
  return new Promise<boolean>((resolve) => {
    let timer: number;
    let stop: () => void;
    function finish(valid: boolean) {
      stop();
      window.clearTimeout(timer);
      resolve(valid);
    }
    stop = watch([ready, state.epoch], ([shown, epoch]) => {
      if (epoch !== stamp || shown) finish(shown && epoch === stamp);
    });
    timer = window.setTimeout(() => finish(false), 30_000);
  });
}

// 当前项必须仍然是本次选择通过的项目。
async function passOne(state: Slot, write: Write, row: Item) {
  const data = state.draft.value[row.item ?? ''];
  if (data?.choice !== 'pass') return false;
  const input = () => decide(row, data, state.seen.value);
  if (!(await waitForDisplay(state, () => Boolean(input())))) return false;
  const result = input();
  if (!result || state.conflict.value) return false;
  return write({
    method: 'VerifyEntryItem',
    body: { target: state.view.value?.target, ...result },
  });
}

// 按当前版本重新选取全部退回项，理由只含员工可见内容。
async function returnAll(state: Slot, write: Write, rows: Item[]) {
  const read = () =>
    rows.map((row) =>
      decide(row, state.draft.value[row.item ?? ''] ?? {}, state.seen.value),
    );
  const ready = () => read().every((item) => item?.pass === false);
  if (rows.length === 0 || !(await waitForDisplay(state, ready))) return false;
  const returns = read().flatMap((item) => {
    if (!item || item.pass) return [];
    const { generation, readKey, explanation, otherOwner } = item;
    return [{ item: item.item, generation, readKey, explanation, otherOwner }];
  });
  if (returns.length !== rows.length) return false;
  const body = { target: state.view.value?.target, returns };
  return write({ method: 'VerifyEntryItem', body, finish: true });
}

// 先保存通过项，再按确认内容整批退回。
async function processRows(
  state: Slot,
  write: Write,
  selected: Item[],
  back: boolean,
) {
  const stamp = state.epoch.value;
  state.saving.value = true;
  const pass = (row: Item) =>
    state.draft.value[row.item ?? '']?.choice === 'pass';
  const returns = selected.filter((row) => !pass(row));
  try {
    for (const row of selected.filter((row) => pass(row))) {
      if (!(await passOne(state, write, row)) || state.conflict.value)
        return false;
    }
    return back ? await returnAll(state, write, returns) : true;
  } finally {
    if (stamp === state.epoch.value) state.saving.value = false;
  }
}

// 仅重试识别，不能把人工结论一并提交。
function retryReading(state: Slot, write: Write) {
  return ({ item, generation }: Item) => {
    const body = {
      target: state.view.value?.target,
      item,
      generation,
      retryRecognition: true,
    };
    return write({ method: 'VerifyEntryItem', body });
  };
}

// 区分仅保存通过项和确认整批退回。
function selectedRows(state: Slot, write: Write, back: boolean) {
  const { valid, selected, returns } = currentSummary(state);
  if (
    !valid ||
    selected.length === 0 ||
    state.saving.value ||
    state.conflict.value
  )
    return false;
  if (!back && returns === selected.length) return false;
  return processRows(state, write, selected, back);
}

// 使用当前展示的原单计算可办理范围。
function currentSummary(state: Slot) {
  return summarize(
    state.view.value?.items ?? [],
    state.draft.value,
    state.seen.value,
  );
}

// 同一组动作共用当前核验的在途状态。
function decisions(state: Slot, write: Write) {
  return {
    summary: computed(() => currentSummary(state)),
    retry: retryReading(state, write),
    save: () => selectedRows(state, write, false),
    sendBack: () => selectedRows(state, write, true),
    resolve: dispute(state, write),
  };
}

// 只有明确确认核实结果并给出说明才允许解决异议。
function dispute(state: Slot, write: Write) {
  return async (wrong: boolean, note: string) => {
    const reason = note.trim();
    const target = state.view.value?.target;
    const body = { target, wrong, reason };
    if (
      !reason ||
      !target ||
      !(await write({ method: 'ResolveEntryDispute', body }))
    )
      throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  };
}

// 逐项保存会递增版本，中间版只读下一笔写入依赖的原件。
function originals(state: Slot, row: View) {
  const files = row.originals ?? [];
  if (!state.saving.value) return files;
  const { selected } = currentSummary(state);
  const pass = selected.find(
    (field) => state.draft.value[field.item ?? '']?.choice === 'pass',
  );
  const next = pass ? [pass] : selected;
  const slots = new Set(
    next.flatMap((field) => proofSlots(field, state.seen.value)),
  );
  return files.filter((file) => slots.has(materialSlot(file.category ?? '')));
}

// 受控读写与当前抽屉同生效、同清空。
function reads(state: Slot, verify: Verify, read: Read, reload: Refresh) {
  const load = (id: string, purpose: 'DETAIL' | 'VERIFY' = 'VERIFY') => {
    reset(state);
    return run(
      state,
      async () => replace(state, await read(id, purpose)),
      'failed',
    );
  };
  const lookup = () => run(state, () => reload(), 'failed');
  const photos = computed(() => {
    const row = state.view.value;
    return row
      ? originals(state, row).map((file) => preview(state, verify, row, file))
      : [];
  });
  return { load, lookup, photos };
}

// 连接受控单据、材料与抽屉，退出时一并清空。
export function useVerification() {
  const state = blank();
  const clear = () => reset(state);
  const { verify } = usePersonnel(clear);
  const read = reader(state, verify);
  const reload = refresh(state, read);
  const write = writer(state, verify, reload);
  return {
    ...state,
    ...decisions(state, write),
    ...reads(state, verify, read, reload),
    clear,
  };
}
