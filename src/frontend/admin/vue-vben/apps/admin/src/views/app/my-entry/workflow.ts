import type { EntryData } from './shared/fields';

// 本人单据的读取、补交、回查与幂等提交，只保留本页内存。
import type { MaterialPart, PersonnelGroups, PersonnelResult } from '#/api';

import type { Ref } from 'vue';
import { computed, ref, shallowRef, watch } from 'vue';

import { $t } from '@vben/locales';
import { useAccessStore } from '@vben/stores';

import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  personnelPaging,
  personnelPatch,
  usePersonnel,
} from '#/api';
import { showToast } from '#/components/os/toast';

import {
  materialSources,
  outcome,
  readingHints,
  uploadCode,
  uploadedSlots,
  waitingForHints,
} from './material-view';
import { sameEntry } from './same';
import { entryFields, entryMaterials, missingEntry } from './shared/fields';
import { text } from './words';

type Self = PersonnelGroups['self'];
export type Entry = PersonnelResult<Self['ReadMyEntry']>;
type Command = {
  body: Parameters<Self['AnswerMyEntry']>[0] &
    Parameters<Self['SaveMyEntry']>[0]; // 当前办理参数
  method: 'AnswerMyEntry' | 'DeclareMyEntry' | 'SaveMyEntry'; // 办理方式
};
type Diff = { after?: string; before?: string; key: string }; // 最新值和待提交内容

// 三个写操作都必须绑定同一张单和当前填写代次。
function target({ caseId, epoch, revision, version }: Entry) {
  return { caseId, epoch, revision, version };
}

// 列表之外的单据与无权、查无此单统一处理。
function denied(): never {
  throw Object.assign(new Error('PER_NOT_FOUND'), { code: 404 });
}

// 下载当前本人投影，拒绝错单回包。
async function details(self: Self, caseId: string) {
  const status = await self.ReadMyEntryStatus({ caseId });
  if (status.caseId !== caseId || !status.accessState) denied();
  const row = await self.ReadMyEntry({ caseId });
  if (row.caseId !== caseId) denied();
  return row;
}

// 切换单据、授权失效和离开时一并清空敏感草稿。
function draftState() {
  const view = shallowRef<Entry>(); // 原单
  const hints = shallowRef<Entry['hints']>(); // 同版原件的最新识别提示
  const values = ref<Record<string, string>>({}); // 当前输入
  const truth = ref(false); // 本次声明
  const checked = ref<string[]>([]); // 已确认只读项
  const uploaded = ref<string[]>([]); // 当前已交类别
  const both = ref(false); // 同份文件含两面
  const conflict = ref<Diff[]>([]); // 仅显示仍可编辑的差异
  const data = computed<EntryData>(() => ({
    values: values.value,
    allowed: view.value?.actions?.includes('SAVE')
      ? (view.value.allowed ?? [])
      : [],
    both: both.value,
    uploaded: uploaded.value,
    reasons: view.value?.reasons,
    hints: readingHints(hints.value),
  }));
  // 初次和成功后均使用已保存的值。
  const form = { values, truth, checked, uploaded, both, conflict };
  return { view, hints, data, ...form };
}

type Draft = ReturnType<typeof draftState>;

// 重读保留的变更只合入仍开放的字段，清除旧确认。
function replace(draft: Draft, row?: Entry, keep: Record<string, string> = {}) {
  draft.view.value = row;
  draft.hints.value = row?.hints;
  if (row?.materials) {
    draft.uploaded.value = uploadedSlots(row.materials);
    draft.both.value = draft.uploaded.value.includes('ID_BOTH');
  }
  draft.values.value = { ...row?.values };
  draft.truth.value = false;
  draft.checked.value = [];
  draft.conflict.value = [];
  for (const key of draft.data.value.allowed) {
    if (keep[key] !== undefined) draft.values.value[key] = keep[key];
  }
}

// 已有现值只读，只有明确允许的修改才进掩码。
function changes(draft: Draft) {
  const keys = entryFields(draft.data.value)
    .filter((row) => row.editable)
    .map((row) => row.key);
  const { mask } = personnelPatch(
    draft.view.value?.values ?? {},
    draft.values.value,
    keys,
  );
  // 掩码只包含有定义的输入，避免发送未授权的空字段。
  const values: Record<string, string> = {};
  for (const key of mask) {
    const value = draft.values.value[key];
    if (value !== undefined) values[key] = value;
  }
  return { mask, values };
}

// 读取序号和在途状态与授权一并释放。
function operationState() {
  const busy = ref(false); // 保存与加载防连点
  const pending = ref(false); // 未查清时只允许查询
  const sent = shallowRef<Command>(); // 还没有结果的那次办理
  const unsent = shallowRef<Command>(); // 已查明没有送到，可以原样再送
  const invalid = ref(false); // 填写内容没有通过核对
  const failure = ref(''); // 可公开的错误提示
  const inaccessible = ref(false); // 失权后只能明确返回本人入口
  const serial = ref(0); // 取消迟到的读操作
  const selected = ref<string>(); // 仅在内存保留当前选择，用于失败重读
  const ids = ref<string[]>([]); // 本人可打开的单据
  const page = ref(1); // 列表当前页
  const total = ref('0'); // 总数按文本处理
  return {
    busy,
    pending,
    sent,
    unsent,
    invalid,
    failure,
    serial,
    ids,
    page,
    total,
    selected,
    inaccessible,
  };
}

// 本次只读确认与真实性声明同步验证。
function confirmations(draft: Draft) {
  const confirmKeys = computed(() =>
    Object.keys(draft.view.value?.confirm ?? {}),
  );
  const ready = computed(
    () =>
      draft.truth.value &&
      missingEntry(draft.data.value).length === 0 &&
      confirmKeys.value.every((key) => draft.checked.value.includes(key)),
  );
  return { confirmKeys, ready };
}

// 页面状态与当前草稿一起释放。
function entryState() {
  const draft = draftState();
  const operations = operationState();
  const dirty = computed(() => changes(draft).mask.length > 0);
  const blocked = computed(
    () =>
      operations.busy.value ||
      operations.pending.value ||
      draft.conflict.value.length > 0,
  );
  const can = (action: string) =>
    Boolean(draft.view.value?.actions?.includes(action));
  const actions = { dirty, blocked, can };
  return { ...draft, ...operations, ...confirmations(draft), ...actions };
}
type State = ReturnType<typeof entryState>;

// 限定可选范围，拒绝列表之外的地址。
function selectEntry(
  state: State,
  list: PersonnelResult<Self['ListMyEntries']>,
  page: number,
  id?: string,
) {
  state.ids.value = (list.items ?? []).flatMap((row) =>
    row.caseId ? [row.caseId] : [],
  );
  state.page.value = page;
  state.total.value = list.total ?? '0';
  if (id && !state.ids.value.includes(id)) denied();
  state.selected.value = id ?? state.ids.value[0];
  return state.selected.value;
}

// 传输层先清场再抛出本次拒绝；已有新页面时不得污染后续请求。
function rejectedHere(state: State, stamp: number, error: unknown) {
  const code = personnelFailure(error);
  const justCleared =
    state.serial.value === stamp + 1 && !state.view.value && !state.busy.value;
  return justCleared && (code === 403 || code === 404);
}

// 记住列表请求本身的目标，断网重试不回到前一页。
function remember(state: State, id: string | undefined, page: number) {
  state.selected.value = id;
  state.page.value = page;
}

// 只从本人列表打开单据。清场、后一次选择都会废弃旧请求。
function readers(state: State, self: Self, clear: () => void) {
  return async (id?: string, page = state.page.value) => {
    clear();
    remember(state, id, page);
    const stamp = state.serial.value;
    const current = () => stamp === state.serial.value;
    state.busy.value = true;
    try {
      const paging = personnelPaging({ page, pageSize: 20 });
      const list = await self.ListMyEntries(paging);
      if (!current()) return;
      const key = selectEntry(state, list, page, id);
      if (key) await readSelected(state, self, key, current);
    } catch (error) {
      if (current() || rejectedHere(state, stamp, error))
        readError(state, error);
    } finally {
      if (current()) state.busy.value = false;
    }
  };
}

// 页面切换前到达的旧内容不能覆盖新单。
async function readSelected(
  state: State,
  self: Self,
  key: string,
  current: () => boolean,
) {
  const row = await details(self, key);
  if (current()) replace(state, row);
}

// 登录过期后本人会被带到登录页，提示跟着过去，照实说没存的要再填。
function signedOut() {
  const message = text('expired');
  showToast(message);
  return message;
}

// 失权直接清空；只展示业务文案，不透传后端错误内容。
function readError(state: State, error: unknown) {
  const code = personnelFailure(error);
  if (code === 'cancelled') return;
  if (code === 403 || code === 404 || code === 401) {
    replace(state);
    state.ids.value = [];
    state.selected.value = undefined;
    state.inaccessible.value = true;
    state.failure.value = code === 401 ? signedOut() : $t('myEntry.denied');
  } else state.failure.value = $t('myEntry.loadError');
}

// 同一版的回读不代表办理结果已确认。
function unchanged(latest: Entry, old: Entry) {
  return (
    latest.version === old.version &&
    latest.stage === old.stage &&
    latest.epoch === old.epoch
  );
}

// 后台可能晚于上传完成。只取仍属当前填写版本的提示，保留输入和声明。
async function refreshHints(state: State, self: Self, old: Entry) {
  if (!old.caseId || state.view.value !== old) return false;
  try {
    const latest = await details(self, old.caseId);
    if (state.view.value !== old || !unchanged(latest, old)) return false;
    if (old.revision !== latest.revision) return false;
    if (state.blocked.value) return true;
    state.hints.value = latest.hints;
    return waitingForHints(latest);
  } catch (error) {
    if (state.view.value !== old) return false;
    const code = personnelFailure(error);
    if (code !== 401 && code !== 403 && code !== 404)
      return code !== 'cancelled';
    readError(state, error);
    return false;
  }
}

// 每五秒至多一轮，等待至多二十四轮。后台不可用时不阻塞提交。
function hintTimer(state: State, self: Self, row: Entry) {
  let remaining = 24;
  let timer: ReturnType<typeof setTimeout>;
  const tick = async () => {
    if (remaining === 0) return;
    const visible = !document.hidden && !state.blocked.value;
    if (visible && !(await refreshHints(state, self, row))) return;
    if (--remaining > 0) timer = setTimeout(tick, 5000);
  };
  timer = setTimeout(tick, 5000);
  return () => {
    remaining = 0;
    clearTimeout(timer);
  };
}

// 切换原件、提交、退出或卸载时清理，防止旧单继续查询。
function observeHints(state: State, self: Self, active: Ref<boolean>) {
  return watch(
    [state.view, active],
    ([row, on], _, cleanup) => {
      if (on && row && waitingForHints(row))
        cleanup(hintTimer(state, self, row));
    },
    { immediate: true },
  );
}

// 结果待核、版本冲突时只读最新内容，仍在办理的原操作不重发。
function refresh(state: State, self: Self) {
  return async (reason: 'conflict' | 'lookup' | 'saved' | 'upload') => {
    const old = state.view.value;
    if (!old?.caseId) return false;
    const latest = await details(self, old.caseId);
    if (state.view.value !== old) return false;
    if (reason === 'lookup' && unchanged(latest, old)) return false;
    // 只在明确确认保存后舍弃草稿。
    const patch = reason === 'saved' ? {} : changes(state).values;
    replace(state, latest, patch);
    state.pending.value = false;
    state.unsent.value = undefined;
    state.failure.value = '';
    if (reason === 'conflict') compare(state);
    if (reason === 'lookup') verify(state, old);
    return true;
  };
}

// 不再允许修改的项不进入冲突对照。
function compare(state: State) {
  adopt(state);
  state.conflict.value = changes(state).mask.map((key) => ({
    key,
    before: state.view.value?.values?.[key],
    after: state.values.value[key],
  }));
  if (state.conflict.value.length === 0)
    state.failure.value = $t('myEntry.submitAgain');
}

// 只是写法不同的换成已存的写法，不当成两边不一样。
function adopt(state: State) {
  const saved = state.view.value?.values ?? {};
  for (const key of changes(state).mask) {
    const value = saved[key];
    if (value && sameEntry(key, value, state.values.value[key]))
      state.values.value[key] = value;
  }
}

// 查到新版本时，先看上次的事办成没有，办成了就不再要求核对。
function verify(state: State, old: Entry) {
  const command = state.sent.value;
  compare(state);
  // 查的是照片时，没保存的文字不算别处改过，只列后台真的变了的。
  if (!command)
    state.conflict.value = state.conflict.value.filter(
      ({ key, before }) => before !== old.values?.[key],
    );
  if (state.conflict.value.length === 0 && landed(state, command))
    state.failure.value = '';
  state.sent.value = undefined;
}

// 保存看内容是否一致，提交和答复看这一步是否已经过去。
function landed(state: State, command?: Command) {
  if (command?.method === 'DeclareMyEntry')
    return !state.can('SUBMIT') && !state.can('SUPPLEMENT');
  if (command?.method === 'AnswerMyEntry')
    return !state.can(command.body.action ?? 'CONFIRM');
  return true;
}

// 没有回执的可能是办理，也可能是某一份照片，说法不同。
function noReply(state: State) {
  return text(state.sent.value ? 'noReply' : 'uploadNoReply');
}

// 写入失败时保留输入并按故障类型限制下一步。
async function writeError(
  state: State,
  error: unknown,
  reload: ReturnType<typeof refresh>,
) {
  const code = personnelFailure(error);
  if (code === 401 || code === 403 || code === 404)
    return readError(state, error);
  // 没有回执时说清内容还在，由本人查明结果后再决定。
  const lost = code === 'network' || code === 503;
  state.failure.value = lost ? noReply(state) : personnelMessage(error);
  state.invalid.value = code === 400;
  state.pending.value = lost || code === 409;
  if (code !== 409) return;
  try {
    await reload('conflict');
  } catch (error_) {
    readError(state, error_);
  }
}

// 一张单据的办理。没有回执时用原请求号和原内容再送，后台只受理一次。
function commandFor(self: Self) {
  let last: Command; // 没有回执的那次内容
  const send = personnelCommand<Command, unknown>(
    ({ method, body, requestId }) => self[method]({ ...body, requestId }),
    async (requestId) => ({
      done: true,
      value: await self[last.method]({ ...last.body, requestId }),
    }),
  );
  return (command: Command) => {
    last = command;
    return send(command);
  };
}

// 为同一投影保留原请求号，切换单据后旧资料可直接回收。
function requestFor(self: Self) {
  const create = () => commandFor(self);
  const requests = new WeakMap<Entry, ReturnType<typeof create>>();
  return (row: Entry) => {
    const send = requests.get(row) ?? create();
    requests.set(row, send);
    return send;
  };
}

// 同次提交只有一个在途命令。
function writer(state: State, self: Self, reload: ReturnType<typeof refresh>) {
  const request = requestFor(self);
  return async (command: Command) => {
    const row = state.view.value;
    if (!row || state.blocked.value) return false;
    begin(state, command);
    try {
      await request(row)(command);
      if (state.view.value !== row) return false;
      state.pending.value = true;
      return await reload('saved');
    } catch (error) {
      await writeError(state, error, reload);
      return false;
    } finally {
      state.busy.value = false;
      if (!state.pending.value) state.sent.value = undefined;
    }
  };
}

// 每次办理先撤下上一次的错误提示。
function begin(state: State, command: Command) {
  state.busy.value = true;
  state.invalid.value = false;
  state.unsent.value = undefined;
  state.sent.value = command;
}

// 只有查明没有送到，才能把原内容再送一次。
function resendCommand(state: State, write: ReturnType<typeof writer>) {
  return async () => {
    const command = state.unsent.value;
    if (!command || state.busy.value) return false;
    state.pending.value = false;
    return write(command);
  };
}

// 本人保存不夹带声明或只读确认。
function saveDraft(state: State, write: ReturnType<typeof writer>) {
  const row = state.view.value;
  if (!row || !state.can('SAVE')) return false;
  if (!state.dirty.value) return true;
  return write({
    method: 'SaveMyEntry',
    body: { ...target(row), ...changes(state) },
  });
}

// 只读重认允许零项改动，明确声明后才发出请求。
function declareDraft(state: State, write: ReturnType<typeof writer>) {
  const row = state.view.value;
  if (!row || !state.ready.value) return false;
  if (!state.can('SUBMIT') && !state.can('SUPPLEMENT')) return false;
  const body = {
    ...target(row),
    ...changes(state),
    truth: true,
    confirm: row.confirm,
  };
  return write({ method: 'DeclareMyEntry', body });
}

// 报错必须选中有权核对的字段，确认时不携带旧原因。
function response(state: State, write: ReturnType<typeof writer>) {
  return (fields?: string[], reason?: string) => {
    const row = state.view.value;
    const action = fields ? 'DISPUTE' : 'CONFIRM';
    if (!row || !state.can(action)) return false;
    if (fields && (fields.length === 0 || !reason?.trim())) return false;
    const issue = fields ? { fields, reason: reason?.trim() } : {};
    return write({
      method: 'AnswerMyEntry',
      body: { ...target(row), action, ...issue },
    });
  };
}

// 手动回查不会产生写操作。
function lookupResult(state: State, reload: ReturnType<typeof refresh>) {
  return async () => {
    if (state.busy.value || !state.pending.value) return;
    state.busy.value = true;
    try {
      const settled = await reload('lookup');
      if (!settled && state.pending.value) notReceived(state);
    } catch (error) {
      lookupError(state, error);
    } finally {
      state.busy.value = false;
    }
  };
}

// 单据还是原来那一版，说明没有送到。办理可以再送，照片由那一份自己重传。
function notReceived(state: State) {
  const command = state.sent.value;
  state.unsent.value = command;
  state.pending.value = Boolean(command);
  state.failure.value = text(command ? 'notReceived' : 'uploadNotReceived');
}

// 查询时仍连不上，内容和待查状态都留着。
function lookupError(state: State, error: unknown) {
  const code = personnelFailure(error);
  if (code === 'network' || code === 503)
    state.failure.value = text('stillOffline');
  else readError(state, error);
}

// 分块必须使用首块的目标，禁止将未完成传输续到其他单据。
function uploadContext() {
  const slots = new WeakMap<Entry, Map<string, string>>();
  return (state: State, category: string, part: MaterialPart) => {
    const row = state.view.value;
    if (!row) denied();
    const requests = slots.get(row) ?? new Map<string, string>();
    // 最后一步没有回执时，同一份按原请求号再问一次，不算新的办理。
    const again =
      part.phase === 'ATTACH' &&
      state.pending.value &&
      !state.busy.value &&
      requests.get(category) === part.requestId;
    if (state.blocked.value && !again) denied();
    const allowed = entryMaterials(state.data.value).some(
      (item) => item.category === category && item.editable,
    );
    if (!allowed) denied();
    if (part.phase === 'BEGIN') requests.set(category, part.requestId);
    if (part.phase === 'PART' && requests.get(category) !== part.requestId)
      denied();
    slots.set(row, requests);
    return row;
  };
}

// 材料归单成功后回读；读失败也禁止重办。
async function attached(
  state: State,
  category: string,
  reload: ReturnType<typeof refresh>,
) {
  state.pending.value = true;
  // 新版本可用后再显示重拍，避免下一份材料交给即将卸载的旧表单。
  const stamp = state.serial.value;
  if (!(await reload('upload')) || state.serial.value !== stamp) return;
  // 有完整清单时服从服务端回读，省略清单时才沿用本次成功回执。
  if (!state.view.value?.materials)
    state.uploaded.value = [...new Set([category, ...state.uploaded.value])];
}

// 上传被拒时只复核原单，切换单据或本人会话后丢弃迟到的结果。
function transferred(latest: Entry, row: Entry) {
  return (
    ['CANCELLED', 'TERMINATED'].includes(latest.stage ?? '') ||
    latest.epoch !== row.epoch
  );
}

// 同一单据只按最新授权保留可编辑项。
async function recheckUpload(state: State, self: Self, row: Entry) {
  const stamp = state.serial.value;
  if (!row.caseId || state.view.value !== row) return;
  try {
    const latest = await details(self, row.caseId);
    if (state.view.value !== row) return;
    if (transferred(latest, row)) {
      clearEntry(state);
      return readError(state, { code: 403 });
    }
    // 只合入仍获准修改的输入，不沿用已收回的字段。
    replace(state, latest, changes(state).values);
    state.failure.value = $t('myEntry.uploadDenied');
  } catch (error) {
    if (state.view.value === row || rejectedHere(state, stamp, error))
      readError(state, error);
  }
}

// 归单阶段结果不明或单据冲突时只允许查询。
async function uploadError(
  state: State,
  reload: ReturnType<typeof refresh>,
  part: MaterialPart,
  error: unknown,
) {
  if (part.phase === 'ATTACH' || personnelFailure(error) === 409)
    await writeError(state, error, reload);
  throw error;
}

// 对应槽位的第一页以序号一上传。
function uploadInput(row: Entry, part: MaterialPart, category: string) {
  return {
    ...target(row),
    ...part,
    category: uploadCode(category),
    sequence: 1,
  };
}

// 材料每次归单后回读新版本，未保存的文字不丢失。
function uploader(
  state: State,
  self: Self,
  reload: ReturnType<typeof refresh>,
) {
  const context = uploadContext();
  return async (category: string, part: MaterialPart) => {
    const row = context(state, category, part);
    const input = uploadInput(row, part, category);
    try {
      const receipt = await self.UploadMyEntryPhoto(input);
      if (state.view.value !== row)
        throw new DOMException('已切换单据', 'AbortError');
      if (part.phase === 'ATTACH' && receipt.assetId)
        await attached(state, category, reload);
      return receipt;
    } catch (error) {
      const code = personnelFailure(error);
      if (code !== 403 && code !== 404)
        return uploadError(state, reload, part, error);
      await recheckUpload(state, self, row);
      throw error;
    }
  };
}

// 清除所有本地内容并阻止迟到的本人资料回填。
function clearEntry(state: State) {
  state.serial.value++;
  state.inaccessible.value = false;
  state.selected.value = undefined;
  replace(state);
  state.ids.value = [];
  state.uploaded.value = [];
  state.both.value = false;
  state.busy.value = false;
  state.failure.value = '';
  state.pending.value = false;
  state.sent.value = undefined;
  state.unsent.value = undefined;
  state.invalid.value = false;
}

// 会话失效时公共层先清场。还有没存的内容就提示一句，其他清场不提示。
function expire(state: State) {
  const typed = state.dirty.value || state.busy.value;
  clearEntry(state);
  if (typed && !useAccessStore().accessToken) signedOut();
}

// 本人答复结果和原件入口随原单失效。
function selfReview(state: State, self: Self) {
  const answerInfo = computed(() => outcome(state.view.value));
  const sources = computed(() => {
    const current = state.view.value;
    return materialSources(current, self, () => state.view.value === current);
  });
  return { answerInfo, sources };
}

// 组件注册清场后再创建办理命令。
export function useMyEntry() {
  const state = entryState();
  const clear = () => clearEntry(state);
  const { self } = usePersonnel(() => expire(state));
  const reload = refresh(state, self);
  const write = writer(state, self, reload);
  const load = readers(state, self, clear); // 选择和重试走同一授权列表
  // 编排本人页面的受控读写。
  return {
    ...state,
    clear,
    ...selfReview(state, self),
    followHints: (active: Ref<boolean>) => observeHints(state, self, active),
    save: () => saveDraft(state, write),
    declare: () => declareDraft(state, write),
    load,
    retry: () => load(state.selected.value),
    change: changeField(state),
    answer: response(state, write),
    resend: resendCommand(state, write),
    lookup: lookupResult(state, reload),
    upload: uploader(state, self, reload),
  };
}

// 代录、回查和冲突期间禁止从旧控件改值。
function changeField(state: State) {
  return (key: string, value: string) => {
    if (state.blocked.value || !state.data.value.allowed.includes(key)) return;
    state.values.value[key] = value;
    state.truth.value = false;
  };
}
