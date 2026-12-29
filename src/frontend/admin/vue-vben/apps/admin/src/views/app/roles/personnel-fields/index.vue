<script setup lang="ts">
// 资料权限主页面组合线稿 51～55，不在前端另设菜单或角色权限判断。
import type { FieldCompany } from './field-catalog';
import type { FieldCell, FieldPreview } from './field-matrix';

import {
  computed,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from 'vue';

import { Page } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { usePersonnel } from '#/api';
import { useBooks } from '#/views/app/books/use-books';

import { readFieldCatalog } from './field-catalog';
import HistoryView from './field-history.vue';
import { matrixFields } from './field-label';
import { countFieldChanges, setFieldCell } from './field-matrix';
import MatrixView from './field-matrix.vue';
import PreviewView from './field-preview.vue';
import { FieldSession } from './field-session';

const books = useBooks();
const session = reactive(new FieldSession(usePersonnel().fields));
const scope = ref<{ companyKey: string; orgId?: number }>({ companyKey: '' });
const companies = ref<FieldCompany[]>([]);
const companySource = ref<FieldPreview>();
const notices = ref<string[]>([]);
const tab = ref('settings');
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
const scopeHint = computed(() =>
  scope.value.orgId
    ? $t('personnelFields.storeHint')
    : $t('personnelFields.companyHint'),
);

// 失权、切账或退出时立即清理草稿和提示。
function clearSession() {
  session.source = undefined;
  session.draft = [];
  session.previewData = undefined;
  companySource.value = undefined;
  companies.value = [];
  notices.value = [];
}
usePersonnel(clearSession);

// 每次切换范围先清空旧内容，再读取新矩阵。
async function selectScope(next: { companyKey: string; orgId?: number }) {
  scope.value = next;
  companySource.value = undefined;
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

// 保存成功后提示并回读其他负责人通知。
async function save() {
  await session.save(scope.value);
  if (!session.issue) {
    notification.success({ message: $t('personnelFields.saved') });
    await loadNotices();
  }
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
  scope.value = { companyKey: '' };
  try {
    companies.value = await readFieldCatalog(usePersonnel().fields);
    const companyKey = companies.value[0]?.companyKey;
    if (companyKey) await selectScope({ companyKey });
  } catch {
    session.issue = 'readFailed';
  }
}

// 账套变化只触发目录重读，不把账套编号当作公司键。
watch(
  () => books.session.state.bookId,
  (bookId) => {
    if (bookId) void loadCatalog();
    else clearSession();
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
  <Page auto-content-height>
    <a-alert
      v-if="notices.length > 0"
      class="mb-3"
      type="info"
      show-icon
      :message="$t('personnelFields.notices')"
    />
    <a-tabs v-model:active-key="tab">
      <a-tab-pane key="settings" :tab="$t('personnelFields.settings')" />
      <a-tab-pane key="history" :tab="$t('personnelFields.history')" />
    </a-tabs>
    <div class="flex min-h-0 flex-1 gap-4 overflow-hidden">
      <aside class="bg-card w-64 shrink-0 overflow-y-auto rounded-md p-4">
        <h3 class="mb-4 font-semibold">
          {{ $t('personnelFields.scopeTitle') }}
        </h3>
        <a-select
          class="mb-3 w-full"
          :value="scope.companyKey || undefined"
          :options="
            companies.map((row) => ({ value: row.companyKey, label: row.name }))
          "
          :placeholder="$t('personnelFields.select')"
          @change="selectCompany"
        />
        <a-button
          block
          :type="!scope.orgId ? 'primary' : 'text'"
          class="mb-2 text-left"
          @click="selectScope({ companyKey: scope.companyKey })"
        >
          {{ $t('personnelFields.companySettings') }}
        </a-button>
        <a-button
          v-for="store in stores"
          :key="store.orgId"
          block
          :type="scope.orgId === store.orgId ? 'primary' : 'text'"
          class="mb-2 flex items-center justify-between text-left"
          @click="
            selectScope({ companyKey: scope.companyKey, orgId: store.orgId })
          "
        >
          <span>{{ store.name }}</span>
          <a-tag v-if="scope.orgId === store.orgId">
            {{
              $t(
                session.mode === 'INDEPENDENT'
                  ? 'personnelFields.independent'
                  : 'personnelFields.inherited',
              )
            }}
          </a-tag>
        </a-button>
      </aside>
      <main class="min-w-0 flex-1 overflow-y-auto">
        <HistoryView
          v-if="tab === 'history' && scope.companyKey"
          :scope="scope"
          :duties="duties"
          :fields="fields"
          :scope-name="scopeName"
        />
        <template v-else>
          <a-alert class="mb-4" type="info" show-icon :message="scopeHint" />
          <a-alert
            v-if="session.issue === 'conflict'"
            class="mb-4"
            type="warning"
            show-icon
            :message="$t('personnelFields.conflictTitle')"
            :description="$t('personnelFields.conflictHint')"
          />
          <a-alert
            v-else-if="session.issue === 'unknown'"
            class="mb-4"
            type="warning"
            show-icon
            :message="$t('personnelFields.unknown')"
          />
          <a-alert
            v-else-if="session.issue === 'rejected' && session.saveMessage"
            type="error"
            show-icon
            :message="session.saveMessage"
          />
          <section class="bg-card rounded-md p-4">
            <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2 class="text-lg font-semibold">{{ scopeName }}</h2>
                <p class="text-muted-foreground">
                  {{ $t('personnelFields.matrixHint') }}
                </p>
              </div>
              <a-radio-group
                v-if="scope.orgId"
                :value="session.mode"
                option-type="button"
                @change="changeMode($event.target.value)"
              >
                <a-radio-button value="INHERIT">
                  {{ $t('personnelFields.inheritCompany') }}
                </a-radio-button>
                <a-radio-button value="INDEPENDENT">
                  {{ $t('personnelFields.independent') }}
                </a-radio-button>
              </a-radio-group>
            </div>
            <a-spin :spinning="session.busy && !session.previewData">
              <a-empty
                v-if="!session.source"
                :description="$t('personnelFields.readFailed')"
              >
                <a-button @click="session.read(scope)">
                  {{ $t('personnelFields.reload') }}
                </a-button>
              </a-empty>
              <MatrixView
                v-else
                :columns="session.draft"
                :disabled="session.busy || session.mode === 'INHERIT'"
                :permissions="session.source?.permissions ?? []"
                :compare-columns="scope.orgId ? companySource?.data : undefined"
                @change="changeCell"
              />
            </a-spin>
            <div
              v-if="session.issue === 'conflict'"
              class="mt-5 grid gap-4 xl:grid-cols-2"
            >
              <section>
                <h3 class="mb-2 font-semibold">
                  {{ $t('personnelFields.latest') }}
                </h3>
                <MatrixView :columns="session.source?.data ?? []" disabled />
              </section>
              <section>
                <h3 class="mb-2 font-semibold">
                  {{ $t('personnelFields.draft') }}
                </h3>
                <MatrixView :columns="session.draft" disabled />
              </section>
            </div>
            <div class="mt-5 flex items-center gap-3">
              <a-button
                :disabled="!changedCount || session.busy"
                @click="session.read(scope)"
              >
                {{ $t('personnelFields.discard') }}
              </a-button>
              <a-button
                type="primary"
                :disabled="!changedCount || session.busy"
                @click="preview"
              >
                {{ $t('personnelFields.previewSave') }}
              </a-button>
              <span
                :class="changedCount ? 'text-warning' : 'text-muted-foreground'"
              >
                {{
                  changedCount
                    ? $t('personnelFields.unsaved', { count: changedCount })
                    : $t('personnelFields.noChanges')
                }}
              </span>
              <a-button
                v-if="session.issue === 'unknown'"
                @click="session.read(scope)"
              >
                {{ $t('personnelFields.reload') }}
              </a-button>
            </div>
          </section>
        </template>
      </main>
    </div>
    <PreviewView
      v-if="session.previewData"
      :open="true"
      :preview="session.previewData"
      v-model:reason="session.reason"
      :can-save="session.canSave"
      :busy="session.busy"
      :scope-name="scopeName"
      @cancel="session.previewData = undefined"
      @save="save"
    />
  </Page>
</template>
