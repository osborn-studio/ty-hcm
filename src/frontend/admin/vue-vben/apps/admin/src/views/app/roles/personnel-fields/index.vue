<script setup lang="ts">
// 资料权限主页面组合线稿 51～55，不在前端另设菜单或角色权限判断。
import type { FieldCompany } from './field-catalog';
import type { FieldCell, FieldColumn, FieldPreview } from './field-matrix';

import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from 'vue';

import { $t } from '@vben/locales';

import { useMediaQuery } from '@vueuse/core';
import {
  Button,
  notification,
  RadioButton,
  RadioGroup,
  Select,
} from 'ant-design-vue';

import { personnelFailure, usePersonnel } from '#/api';
import {
  OsCard,
  OsConflict,
  OsNotice,
  OsPage,
  OsSegment,
  OsState,
} from '#/components/os';
import { useBooks } from '#/views/app/books/use-books';

import { readFieldCatalog } from './field-catalog';
import HistoryView from './field-history.vue';
import {
  cellLabel,
  fieldLabel,
  matrixColumns,
  matrixFields,
} from './field-label';
import ListView from './field-list.vue';
import { countFieldChanges, setFieldCell } from './field-matrix';
import MatrixView from './field-matrix.vue';
import PreviewView from './field-preview.vue';
import { FieldSession } from './field-session';

type Tab = 'history' | 'settings'; // 看设置，或看修改记录

const books = useBooks();
const session = reactive(new FieldSession(usePersonnel().fields));
const scope = ref<{ companyKey: string; orgId?: number }>({ companyKey: '' });
const companies = ref<FieldCompany[]>([]);
const companySource = ref<FieldPreview>();
const notices = ref<string[]>([]);
const tab = ref<Tab>('settings');
// 目录读到哪一步。矩阵自己的读取状态在会话里。
const entry = ref<'denied' | 'failed' | 'loading' | 'ready'>('loading');
const comparing = ref(false); // 两人同时修改的对照是否打开
const previewButton = ref<{ focus: () => void }>(); // 弹窗关掉后焦点回到这里
const latestMissing = ref(false); // 被对方抢先保存后，新设置又没读到
const isPhone = useMediaQuery('(max-width: 760px)'); // 与样式表同一个界线
let noticeTimer: ReturnType<typeof setInterval> | undefined;

// 当前公司与门店名称只取资料权限目录。
const currentCompany = computed(() =>
  companies.value.find((row) => row.companyKey === scope.value.companyKey),
);
const stores = computed(() => currentCompany.value?.stores ?? []);
const scopeName = computed(() => {
  if (scope.value.orgId)
    return (
      stores.value.find((row) => row.orgId === scope.value.orgId)?.name ?? ''
    );
  return currentCompany.value?.name ?? '';
});
const fields = computed(() => matrixFields(session.draft));
const duties = computed(() =>
  session.draft.map((row) => row.duty ?? '').filter(Boolean),
);
const changedCount = computed(() => {
  const cells = countFieldChanges(session.source?.data ?? [], session.draft);
  return cells + Number(session.mode !== session.source?.mode);
});

// 标题写已经保存的现状，没保存的切换不算。
const title = computed(() => {
  if (!scopeName.value) return $t('personnelFields.title');
  const mode = scope.value.orgId ? session.source?.mode : '';
  const key = { INDEPENDENT: 'titleOwn', INHERIT: 'titleInherit' }[mode ?? ''];
  const name = scopeName.value;
  return $t(`osAccess.fields.${key ?? 'title'}`, { name });
});
const tabs = computed<{ label: string; value: Tab }[]>(() => [
  { label: $t('personnelFields.settings'), value: 'settings' },
  { label: $t('personnelFields.history'), value: 'history' },
]);

// 账套没读到时目录也读不了，按读取失败说。
const stage = computed(() => {
  const broken = !books.enabled.value || books.session.issue;
  return entry.value === 'loading' && broken ? 'failed' : entry.value;
});

// 保存没有成功的几种说法，弹窗开着就写在弹窗里。
const problem = computed(() => {
  if (session.issue === 'rejected') return session.saveMessage;
  const texts: Record<string, string> = {
    previewFailed: $t('personnelFields.previewFailed'),
    unknown: $t('personnelFields.unknown'),
  };
  return texts[session.issue] ?? '';
});

// 两人同时修改时，对方的新设置和自己的草稿逐项排开，由对照组件挑出不同的。
const versions = computed(() => {
  const theirs = session.source?.data ?? [];
  const list = matrixColumns(session.draft).flatMap((column) => {
    const other = theirs.find((row) => row.duty === column.duty);
    return Object.keys(column.cells ?? {}).map((field) => ({
      label: `${fieldLabel('duties', column.duty)} · ${fieldLabel('fields', field)}`,
      mine: cellText(column, field),
      theirs: cellText(other, field),
    }));
  });
  const modes = {
    label: $t('osAccess.fields.mode'),
    mine: modeText(session.mode),
    theirs: modeText(session.source?.mode),
  };
  return [modes, ...list].filter((row) => row.mine !== row.theirs);
});
const scopeHint = computed(() =>
  scope.value.orgId
    ? $t('personnelFields.storeHint')
    : $t('personnelFields.companyHint'),
);

// 缺单元格与明确不显示都按不显示写。
function cellText(column: FieldColumn | undefined, field: string) {
  return cellLabel(column?.cells?.[field]);
}

// 沿用公司还是单独设置。
function modeText(mode?: string) {
  const key = mode === 'INDEPENDENT' ? 'independent' : 'inheritCompany';
  return $t(`personnelFields.${key}`);
}

// 失权、切账或退出时立即清理草稿和提示。
function clearSession() {
  comparing.value = false;
  latestMissing.value = false;
  session.source = undefined;
  session.draft = [];
  session.previewData = undefined;
  companySource.value = undefined;
  companies.value = [];
  notices.value = [];
}
// 资料被统一收起后不会自己回来，要让人重新读取。
usePersonnel(() => {
  clearSession();
  entry.value = 'failed';
});

// 每次切换范围先清空旧内容，再读取新矩阵。
async function selectScope(next: { companyKey: string; orgId?: number }) {
  scope.value = next;
  companySource.value = undefined;
  comparing.value = false;
  latestMissing.value = false;
  await Promise.all([
    session.read(scope.value),
    loadCompany(next),
    loadNotices(),
  ]);
}

// 门店打开时另读公司原值，只用于黄色差异对照。
async function loadCompany(next: { companyKey: string; orgId?: number }) {
  if (!next.orgId) return;
  try {
    const result = await usePersonnel().fields.ReadFieldMatrix({
      companyKey: next.companyKey,
    });
    if (
      scope.value.companyKey === next.companyKey &&
      scope.value.orgId === next.orgId
    )
      companySource.value = result;
  } catch {
    companySource.value = undefined;
  }
}

// 公司切换只使用目录返回的稳定键。
function selectCompany(companyKey: string) {
  if (companyKey !== scope.value.companyKey) void selectScope({ companyKey });
}

// 修改单个格子后作废旧预览，必须重新核对影响。
function changeCell(duty: string, field: string, value: FieldCell) {
  session.draft = setFieldCell(session.draft, duty, field, value);
  session.previewData = undefined;
}

// 门店可切换独立与沿用，恢复沿用也先预览在办影响。
function changeMode(mode: string) {
  session.mode = mode;
  session.previewData = undefined;
  if (mode === 'INHERIT') void preview();
}

// 有真实差异才请求服务端预览。
async function preview() {
  if (!changedCount.value || session.busy) return;
  await session.preview(scope.value);
}

// 核对期间按钮停用会丢掉焦点，关掉弹窗后还给它，键盘用户不用从头找。
async function focusPreview() {
  await nextTick();
  previewButton.value?.focus();
}

// 返回修改只关弹窗，草稿和原因都留着。
function backEdit() {
  session.previewData = undefined;
  void focusPreview();
}

// 先不选哪一版，改动留在页面上。
function decideLater() {
  comparing.value = false;
  void focusPreview();
}

// 保存成功后提示并回读其他负责人通知。
async function save() {
  const before = session.source;
  await session.save(scope.value);
  if (session.issue === 'conflict') {
    // 还是原来那份，说明对方的新设置没有读到，不能拿旧内容对照。
    latestMissing.value = session.source === before;
    comparing.value = !latestMissing.value;
  }
  if (!session.issue) {
    notification.success({ message: $t('personnelFields.saved') });
    await loadNotices();
  }
}

// 放弃自己的改动，读回服务器上的设置。
async function reload() {
  comparing.value = false;
  latestMissing.value = false;
  await session.read(scope.value);
}

// 留下自己的改动，按对方的新版本重新核对影响。
function keepMine() {
  comparing.value = false;
  void preview();
}

// 通知只含变动时点，不含员工资料或修改明细。
async function loadNotices() {
  const companyKey = scope.value.companyKey;
  if (!companyKey) return;
  try {
    const result = await usePersonnel().fields.FieldNotices({ companyKey });
    if (scope.value.companyKey === companyKey)
      notices.value = result.changedAt ?? [];
  } catch {
    if (scope.value.companyKey === companyKey) notices.value = [];
  }
}

// 首次只取本人可设置的公司目录，再按公司键读取矩阵。
async function loadCatalog() {
  clearSession();
  entry.value = 'loading';
  scope.value = { companyKey: '' };
  try {
    companies.value = await readFieldCatalog(usePersonnel().fields);
    entry.value = 'ready';
    const companyKey = companies.value[0]?.companyKey;
    if (companyKey) await selectScope({ companyKey });
  } catch (error) {
    session.issue = 'readFailed';
    entry.value = personnelFailure(error) === 403 ? 'denied' : 'failed';
  }
}

// 先有账套才读得到目录，哪一步没成就从哪一步重来。
function retry() {
  void (books.session.state.bookId ? loadCatalog() : books.session.load());
}

// 账套变化只触发目录重读，不把账套编号当作公司键。
watch(
  () => books.session.state.bookId,
  (bookId) => {
    if (bookId) return void loadCatalog();
    clearSession();
    entry.value = 'loading';
  },
  { immediate: true },
);
onMounted(() => {
  noticeTimer = setInterval(loadNotices, 10_000);
});
onBeforeUnmount(() => {
  if (noticeTimer) clearInterval(noticeTimer);
  clearSession();
});
</script>

<template>
  <OsPage :description="scopeName ? scopeHint : undefined" :title="title">
    <!-- 目录没读到、没权限、没有公司，都先说清楚，不露出空的设置。 -->
    <OsState
      v-if="stage !== 'ready'"
      :kind="stage"
      :title="
        stage === 'denied'
          ? $t('osAccess.fields.denied')
          : $t('osAccess.fields.catalog')
      "
      @retry="retry"
    />
    <OsState
      v-else-if="companies.length === 0"
      kind="empty"
      :title="$t('osAccess.fields.noCompany')"
    >
      <p>{{ $t('osAccess.fields.noCompanyHint') }}</p>
    </OsState>
    <div v-else class="fields">
      <!-- 左边定给哪里设置，窄屏排到上面。 -->
      <OsCard class="fields-scope" :title="$t('personnelFields.scopeTitle')">
        <Select
          :aria-label="$t('osAccess.fields.catalog')"
          :value="scope.companyKey || undefined"
          :options="
            companies.map((row) => ({ value: row.companyKey, label: row.name }))
          "
          :placeholder="$t('personnelFields.select')"
          @change="selectCompany(String($event))"
        />
        <div class="fields-places">
          <button
            :aria-pressed="!scope.orgId"
            type="button"
            @click="selectScope({ companyKey: scope.companyKey })"
          >
            {{ $t('personnelFields.companySettings') }}
          </button>
          <!-- 选中的门店写明沿用还是单独设置。 -->
          <button
            v-for="store in stores"
            :key="store.orgId"
            :aria-pressed="scope.orgId === store.orgId"
            type="button"
            @click="
              selectScope({ companyKey: scope.companyKey, orgId: store.orgId })
            "
          >
            <span>{{ store.name }}</span>
            <small v-if="scope.orgId === store.orgId && session.source">
              {{
                $t(
                  session.mode === 'INDEPENDENT'
                    ? 'personnelFields.independent'
                    : 'personnelFields.inherited',
                )
              }}
            </small>
          </button>
        </div>
      </OsCard>
      <div class="fields-main">
        <OsNotice v-if="notices.length > 0">
          {{ $t('personnelFields.notices') }}
        </OsNotice>
        <OsSegment
          v-model="tab"
          class="fields-tabs"
          :label="$t('osAccess.fields.view')"
          :options="tabs"
        />
        <HistoryView
          v-if="tab === 'history' && scope.companyKey"
          :scope="scope"
          :duties="duties"
          :fields="fields"
          :scope-name="scopeName"
        />
        <template v-else>
          <!-- 对方先保存了：能对照就对照，没读到就直说。 -->
          <OsNotice v-if="session.issue === 'conflict'" kind="warn">
            <template v-if="latestMissing">
              {{ $t('osAccess.fields.latestMissing') }}
            </template>
            <template v-else>
              <strong>{{ $t('personnelFields.conflictTitle') }}</strong>
              <div>{{ $t('personnelFields.conflictHint') }}</div>
            </template>
            <template #action>
              <Button v-if="latestMissing" size="small" @click="reload">
                {{ $t('personnelFields.reload') }}
              </Button>
              <Button v-else size="small" @click="comparing = true">
                {{ $t('osAccess.fields.compare') }}
              </Button>
            </template>
          </OsNotice>
          <!-- 核对和保存没成，弹窗关着时写在这里。 -->
          <OsNotice v-else-if="problem && !session.previewData" kind="bad">
            {{ problem }}
            <template v-if="session.issue === 'unknown'" #action>
              <Button size="small" @click="reload">
                {{ $t('personnelFields.reload') }}
              </Button>
            </template>
          </OsNotice>
          <OsCard
            :count="
              session.source
                ? $t('osAccess.fields.kinds', { count: fields.length })
                : undefined
            "
            :title="$t('osAccess.fields.matrix')"
          >
            <OsState
              v-if="!session.source"
              :kind="session.issue === 'readFailed' ? 'failed' : 'loading'"
              :title="title"
              @retry="reload"
            />
            <div v-else class="fields-body">
              <!-- 门店可以沿用公司，也可以单独设置。 -->
              <div v-if="scope.orgId" class="fields-mode">
                <RadioGroup
                  :aria-label="$t('osAccess.fields.mode')"
                  :disabled="session.busy"
                  :value="session.mode"
                  @change="changeMode($event.target.value)"
                >
                  <RadioButton value="INHERIT">
                    {{ $t('personnelFields.inheritCompany') }}
                  </RadioButton>
                  <RadioButton value="INDEPENDENT">
                    {{ $t('personnelFields.independent') }}
                  </RadioButton>
                </RadioGroup>
                <p v-if="session.mode === 'INHERIT'">
                  {{ $t('osAccess.fields.inheritLocked') }}
                </p>
              </div>
              <!-- 手机用清单，其余用表格，同一时刻只有一套。 -->
              <component
                :is="isPhone ? ListView : MatrixView"
                :columns="session.draft"
                :disabled="session.busy || session.mode === 'INHERIT'"
                :permissions="session.source?.permissions ?? []"
                :compare-columns="scope.orgId ? companySource?.data : undefined"
                @change="changeCell"
              />
            </div>
          </OsCard>
          <!-- 没读到设置时不谈改了几处，也没有可保存的。 -->
          <div
            v-if="session.source"
            class="fields-actions"
            :class="{ 'fields-actions-on': changedCount > 0 }"
            data-testid="field-actions"
          >
            <span role="status">
              {{
                changedCount
                  ? $t('personnelFields.unsaved', { count: changedCount })
                  : $t('personnelFields.noChanges')
              }}
            </span>
            <Button :disabled="!changedCount || session.busy" @click="reload">
              {{ $t('personnelFields.discard') }}
            </Button>
            <Button
              ref="previewButton"
              type="primary"
              data-testid="field-preview"
              :disabled="!changedCount || session.busy"
              :loading="session.busy && !session.previewData"
              @click="preview"
            >
              {{ $t('personnelFields.previewSave') }}
            </Button>
          </div>
        </template>
      </div>
    </div>
    <!-- 保存前对照、原因和影响。 -->
    <PreviewView
      v-if="session.previewData"
      :open="true"
      :preview="session.previewData"
      v-model:reason="session.reason"
      :can-save="session.canSave"
      :busy="session.busy"
      :problem="problem"
      :scope-name="scopeName"
      @cancel="backEdit"
      @save="save"
    />
    <!-- 两人同时修改，只列不同的项目，由当事人选一版。 -->
    <OsConflict
      :by="$t('osAccess.fields.conflictBy')"
      :open="comparing"
      :rows="versions"
      @later="decideLater"
      @mine="keepMine"
      @theirs="reload"
    />
  </OsPage>
</template>

<style scoped>
/* 左边选范围，右边看设置。窄屏上下排。 */
.fields {
  display: grid;
  grid-template-columns: 240px minmax(0, 1fr);
  gap: var(--os-s4);
  align-items: start;

  @media (width <= 1180px) {
    grid-template-columns: minmax(0, 1fr);
  }
}

.fields-scope :deep(.ant-select) {
  width: 100%;
  max-width: 320px;
}

.fields-places {
  display: flex;
  flex-direction: column;
  gap: var(--os-s1);
  margin-top: var(--os-s2);

  /* 横着排时放得下几个算几个，不撑宽页面。 */
  @media (width <= 1180px) {
    flex-flow: row wrap;
  }
}

.fields-places button {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  justify-content: space-between;
  min-height: var(--os-ctl);
  padding: var(--os-s1) var(--os-s3);
  text-align: left;
  overflow-wrap: anywhere;
  border: var(--os-bw) solid transparent;
  border-radius: var(--os-r-md);

  @media (width <= 1180px) {
    border-color: var(--os-line);
  }

  &:hover {
    background: var(--os-hover);
  }

  &[aria-pressed='true'] {
    font-weight: var(--os-w-bold);
    color: var(--os-action);
    background: var(--os-selected);
  }
}

.fields-places small {
  font-size: var(--os-t-xs);
  font-weight: var(--os-w-normal);
}

.fields-main,
.fields-body {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
  min-width: 0;
}

.fields-tabs {
  align-self: flex-start;
}

/* 设置方式和说明排一行，放不下就换行。 */
.fields-mode {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2) var(--os-s4);
  align-items: center;
}

.fields-mode p {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.fields-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
  justify-content: flex-end;
  padding: var(--os-s3) var(--os-s4);
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-md);
}

/* 手机清单很长，改过以后保存按钮固定在底部，不用翻到最后。 */
.fields-actions-on {
  @media (width <= 760px) {
    position: fixed;
    inset: auto 0 0;
    z-index: 10;

    /* 右下角有「回到顶部」圆钮，给它留出位置，不盖住保存按钮。 */
    padding-right: 72px;
    border-width: var(--os-bw) 0 0;
    border-radius: 0;
  }
}

/* 给固定的按钮让出位置，最后一项不被盖住。 */
.fields-main:has(.fields-actions-on) {
  @media (width <= 760px) {
    padding-bottom: 120px;
  }
}

.fields-actions span[role='status'] {
  flex: 1;
  color: var(--os-ink-2);

  /* 手机上说明单独占一行，按钮平分下一行。 */
  @media (width <= 760px) {
    flex-basis: 100%;
  }
}

/* 窄屏时两个按钮平分一行，左右少留一点，英文也放得下。 */
.fields-actions :deep(.ant-btn) {
  @media (width <= 760px) {
    flex: 1;
    padding-inline: var(--os-s3);
  }
}
</style>
