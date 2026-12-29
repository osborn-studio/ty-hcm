// 本人单据的读取、补交、回查与幂等提交，只保留本页内存。
import type { MaterialPart, PersonnelGroups, PersonnelResult } from '#/api';
import type { EntryData } from './shared/fields';

import { computed, ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  personnelPaging,
  personnelPatch,
  usePersonnel,
} from '#/api';

import { entryFields, entryMaterials, missingEntry } from './shared/fields';

type Self = PersonnelGroups['self'];
export type Entry = PersonnelResult<Self['ReadMyEntry']>;
type Command = {
  method: 'AnswerMyEntry' | 'DeclareMyEntry' | 'SaveMyEntry'; // 办理方式
  body: Parameters<Self['AnswerMyEntry']>[0] &
    Parameters<Self['SaveMyEntry']>[0]; // 当前办理参数
};
type Diff = { key: string; before?: string; after?: string }; // 最新值和待提交内容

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
  }));
  // 初次和成功后均使用已保存的值。
  return { view, values, truth, checked, uploaded, both, conflict, data };
}

type Draft = ReturnType<typeof draftState>;

// 重读保留的变更只合入仍开放的字段，清除旧确认。
function replace(draft: Draft, row?: Entry, keep: Record<string, string> = {}) {
  draft.view.value = row;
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
  return personnelPatch(
    draft.view.value?.values ?? {},
    draft.values.value,
    keys,
  );
}

// 页面状态与当前草稿一起释放。
function entryState() {
  const draft = draftState();
  const busy = ref(false); // 正在读写
  const pending = ref(false); // 只允许查询
  const failure = ref(''); // 本人可见的错误提示
  const ids = ref<string[]>([]); // 本人可打开的单据
  const page = ref(1); // 当前列表页
  const total = ref('0'); // 记录数按文本处理
  const dirty = computed(() => changes(draft).mask.length > 0);
  const blocked = computed(
    () => busy.value || pending.value || draft.conflict.value.length > 0,
  );
  const can = (action: string) =>
    Boolean(draft.view.value?.actions?.includes(action));
  // 必填和逐项确认均不依赖识别提示。
  const confirmKeys = computed(() =>
    Object.keys(draft.view.value?.confirm ?? {}),
  );
  const ready = computed(
    () =>
      draft.truth.value &&
      !missingEntry(draft.data.value).length &&
      confirmKeys.value.every((key) => draft.checked.value.includes(key)),
  );
  return {
    ...draft,
    busy,
    pending,
    failure,
    ids,
    page,
    total,
    dirty,
    blocked,
    can,
    confirmKeys,
    ready,
  };
}
type State = ReturnType<typeof entryState>;

// 本人入口只从授权集合选单，不从网址取得操作对象。
function readers(state: State, self: Self, clear: () => void) {
  let serial = 0; // 后来的选择优先
  return async (id?: string, page = state.page.value) => {
    const stamp = ++serial;
    clear();
    state.busy.value = true;
    try {
      const list = await self.ListMyEntries(
        personnelPaging({ page, pageSize: 20 }),
      );
      if (stamp !== serial) return;
      state.ids.value = (list.items ?? []).flatMap((row) =>
        row.caseId ? [row.caseId] : [],
      );
      state.page.value = page;
      state.total.value = list.total ?? '0';
      if (id && !state.ids.value.includes(id)) denied();
      const key = id ?? state.ids.value[0];
      if (key) await readSelected(state, self, key, () => stamp === serial);
    } catch (error) {
      if (stamp === serial) readError(state, error);
    } finally {
      if (stamp === serial) state.busy.value = false;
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

// 失权直接清空；只展示业务文案，不透传后端错误内容。
function readError(state: State, error: unknown) {
  const code = personnelFailure(error);
  if (code === 'cancelled') return;
  if (code === 403 || code === 404 || code === 401) {
    replace(state);
    state.ids.value = [];
    state.failure.value = $t('myEntry.denied');
  } else state.failure.value = $t('myEntry.loadError');
}

// 结果待核、版本冲突时只读最新内容，仍在办理的原操作不重发。
function refresh(state: State, self: Self) {
  return async (reason: 'conflict' | 'lookup' | 'saved' | 'upload') => {
    const old = state.view.value;
    if (!old?.caseId) return false;
    const latest = await details(self, old.caseId);
    if (state.view.value !== old) return false;
    if (
      reason === 'lookup' &&
      latest.version === old.version &&
      latest.stage === old.stage &&
      latest.epoch === old.epoch
    )
      return false;
    // 只在明确确认保存后舍弃草稿。
    const patch = reason === 'saved' ? {} : changes(state).values;
    replace(state, latest, patch as Record<string, string>);
    state.pending.value = false;
    state.failure.value = '';
    if (reason === 'lookup' || reason === 'conflict') compare(state);
    return true;
  };
}

// 不再允许修改的项不进入冲突对照。
function compare(state: State) {
  state.conflict.value = changes(state).mask.map((key) => ({
    key,
    before: state.view.value?.values?.[key],
    after: state.values.value[key],
  }));
  if (!state.conflict.value.length)
    state.failure.value = $t('myEntry.submitAgain');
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
  state.failure.value = personnelMessage(error);
  state.pending.value = code === 'network' || code === 503 || code === 409;
  if (code !== 409) return;
  try {
    await reload('conflict');
  } catch (cause) {
    readError(state, cause);
  }
}

// 同次提交只有一个在途命令，失败时公共方法按原内容复用请求号。
function writer(state: State, self: Self, reload: ReturnType<typeof refresh>) {
  const create = () =>
    personnelCommand<Command, unknown>(
      ({ method, body, requestId }) => self[method]({ ...body, requestId }),
      async () => ({ done: false }),
    );
  let send = create();
  let original: Entry | undefined; // 仅在已核准的同一份投影中复用请求
  return async (command: Command) => {
    if (state.blocked.value) return false;
    if (original !== state.view.value) send = create();
    original = state.view.value;
    state.busy.value = true;
    try {
      await send(command);
      state.pending.value = true;
      return await reload('saved');
    } catch (error) {
      await writeError(state, error, reload);
      return false;
    } finally {
      state.busy.value = false;
    }
  };
}

// 保存不夹带确认，声明只带本次已核对的版本。
function edits(state: State, write: ReturnType<typeof writer>) {
  function save() {
    if (!state.view.value || !state.can('SAVE')) return false;
    if (!state.dirty.value) return true;
    return write({
      method: 'SaveMyEntry',
      body: { ...target(state.view.value), ...changes(state) },
    });
  }
  // 只读重认允许零项改动。
  function declare() {
    const row = state.view.value;
    if (
      !row ||
      !state.ready.value ||
      !(state.can('SUBMIT') || state.can('SUPPLEMENT'))
    )
      return false;
    const body = {
      ...target(row),
      ...changes(state),
      truth: true,
      confirm: row.confirm,
    };
    return write({ method: 'DeclareMyEntry', body });
  }
  return { save, declare };
}

// 报错必须选中有权核对的字段，确认时不携带旧原因。
function response(state: State, write: ReturnType<typeof writer>) {
  return (fields?: string[], reason?: string) => {
    const row = state.view.value;
    const action = fields ? 'DISPUTE' : 'CONFIRM';
    if (!row || !state.can(action)) return false;
    if (fields && (!fields.length || !reason?.trim())) return false;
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
      await reload('lookup');
    } catch (error) {
      readError(state, error);
    } finally {
      state.busy.value = false;
    }
  };
}

// 材料每次归单后回读新版本，未保存的文字不丢失。
function uploader(
  state: State,
  self: Self,
  reload: ReturnType<typeof refresh>,
) {
  return async (category: string, part: MaterialPart) => {
    const row = state.view.value;
    if (
      !row ||
      state.blocked.value ||
      !entryMaterials(state.data.value).some(
        (r) => r.category === category && r.editable,
      )
    )
      denied();
    try {
      const receipt = await self.UploadMyEntryPhoto({
        ...target(row),
        ...part,
        category,
        sequence: 1,
      });
      if (part.phase === 'ATTACH' && receipt.assetId) {
        state.uploaded.value = [
          ...new Set([...state.uploaded.value, category]),
        ];
        await reload('upload');
      }
      return receipt;
    } catch (error) {
      if (part.phase === 'ATTACH' || personnelFailure(error) === 409)
        await writeError(state, error, reload);
      throw error;
    }
  };
}

// 组件注册清场后再创建办理命令。
export function useMyEntry() {
  const state = entryState();
  const clear = () => {
    replace(state);
    state.ids.value = [];
    state.uploaded.value = [];
    state.both.value = false;
    state.failure.value = '';
    state.pending.value = false;
  };
  const { self } = usePersonnel(clear);
  const reload = refresh(state, self);
  const write = writer(state, self, reload);
  // 编排本人页面的受控读写。
  return {
    ...state,
    ...edits(state, write),
    clear,
    load: readers(state, self, clear),
    change: changeField(state),
    answer: response(state, write),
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
