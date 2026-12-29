// 核验抽屉只持有本次单据与本次授权读取的材料凭据。
import type { PersonnelGroups } from '#/api';
import type { Drafts, Evidence, Original, View } from './decision';

import { computed, ref, shallowRef } from 'vue';
import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  usePersonnel,
} from '#/api';
import { classify, decide, summarize } from './decision';

type Verify = PersonnelGroups['verify'];
type Method = 'ResolveEntryDispute' | 'VerifyEntryItem';
type Request = {
  method: Method;
  body: Parameters<Verify['VerifyEntryItem']>[0] &
    Parameters<Verify['ResolveEntryDispute']>[0];
}; // 受理操作
type Receipt = Awaited<ReturnType<Verify['VerifyEntryItem']>>;
type Slot = ReturnType<typeof blank>;

// 按原件类别准备展示位置，空串仅表示尚未完成。
function category(value?: string) {
  if (value === 'ENTRY_FORM') return 'REGISTRATION';
  if (value === 'OTHER') return 'MATERIALS';
  return value ?? '';
}

// 归档、切换后不复用原单的凭据。
function blank() {
  return {
    view: shallowRef<View>(), // 本次投影
    seen: ref<Evidence>({}), // 当前版展示凭据
    draft: ref<Drafts>({}), // 未受理的选择
    busy: ref(false), // 阻止重复点击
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

// 回执只在服务端确认后交给核验逻辑。
function preview(state: Slot, verify: Verify, row: View, file: Original) {
  const { assetId, edition } = file;
  const key = category(file.category);
  const target = { caseId: row.target?.caseId, assetId, edition };
  const current = () => {
    if (state.view.value !== row) stale();
  };
  return {
    key,
    assetId,
    edition,
    read: async () => {
      current();
      const reply = await verify.ViewEntryMaterial(target);
      current();
      return reply;
    },
    shown: async (readKey: string) => {
      current();
      await verify.AckEntryMaterialView({ ...target, readKey });
      current();
      state.seen.value[key] = readKey;
    },
  };
}

// 对照当前代次，保留未被他人处理且未被换版的选择。
function retained(state: Slot, row?: View) {
  const result: Drafts = {};
  const previous = state.view.value?.items ?? [];
  for (const field of classify(row?.items).pending) {
    const key = field.item ?? '';
    const old = previous.find((item) => item.item === key);
    result[key] =
      old && old.generation === field.generation
        ? (state.draft.value[key] ?? {})
        : {};
  }
  return result;
}

// 每次换版重新取得原件展示回执，禁止沿用上一版。
function replace(state: Slot, row?: View) {
  const files: Evidence = {};
  for (const file of row?.originals ?? []) files[category(file.category)] = '';
  state.draft.value = retained(state, row);
  state.view.value = row;
  state.seen.value = files;
  state.pending.value = false;
  state.conflict.value = false;
  state.failure.value = '';
}

// 只对当前单操作，关窗后迟到的成功或失败不更新界面。
function reset(state: Slot) {
  state.epoch.value++;
  state.busy.value = false;
  replace(state);
}

// 首次加载和回查均按核验用途重新核权。
function reader(state: Slot, verify: Verify) {
  return async (caseId: string) => {
    const stamp = state.epoch.value;
    const row = await verify.ReadEntryVerification({
      caseId,
      purpose: 'VERIFY',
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
async function run(state: Slot, work: () => Promise<void>) {
  const stamp = state.epoch.value;
  state.busy.value = true;
  state.failure.value = '';
  try {
    await work();
    return stamp === state.epoch.value;
  } catch (error) {
    if (stamp === state.epoch.value)
      state.failure.value = personnelMessage(error);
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
    const fresh = await read(old.caseId);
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
async function writeFailure(state: Slot, error: unknown, reload: Refresh) {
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
        return writeFailure(state, error, reload);
      });
      if (state.view.value !== row) stale();
      state.pending.value = true;
      await reload(false, receipt.target?.version);
    });
  };
}

type Write = ReturnType<typeof writer>;

// 无完整人工说明不送出决定。
function decisions(state: Slot, write: Write) {
  const summary = computed(() =>
    summarize(
      state.view.value?.items ?? [],
      state.draft.value,
      state.seen.value,
    ),
  );
  async function save() {
    const { valid, selected } = summary.value;
    const row = selected[0];
    if (!valid || !row) return false;
    const item = decide(
      row,
      state.draft.value[row.item ?? ''] ?? {},
      state.seen.value,
    );
    if (!item) return false;
    return write({
      method: 'VerifyEntryItem',
      body: { target: state.view.value?.target, ...item },
    });
  }
  return { summary, save };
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

// 连接受控单据、材料与抽屉，退出时一并清空。
export function useVerification() {
  const state = blank();
  const clear = () => reset(state);
  const { verify } = usePersonnel(clear);
  const read = reader(state, verify);
  const reload = refresh(state, read);
  const write = writer(state, verify, reload);
  const load = (id: string) => {
    clear();
    return run(state, async () => replace(state, await read(id)));
  };
  const lookup = () => run(state, () => reload());
  const photos = computed(() => {
    const row = state.view.value;
    return (
      row?.originals?.map((file) => preview(state, verify, row, file)) ?? []
    );
  });
  return {
    ...state,
    ...decisions(state, write),
    clear,
    load,
    lookup,
    photos,
    resolve: dispute(state, write),
  };
}
