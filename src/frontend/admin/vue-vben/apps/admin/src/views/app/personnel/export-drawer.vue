<script setup lang="ts">
// 导出以提交过的查询为准，关闭抽屉保留本人本页已受理的进度。
import type { DailyQuery } from './roster-daily';
import type { ExportReply } from './roster-export';

import { computed, onBeforeUnmount, ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { Modal, notification } from 'ant-design-vue';

import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  usePersonnel,
} from '#/api';

import { dailyTabs } from './roster-daily';
import {
  exportFields,
  exportInput,
  exportPreview,
  exportState,
  exportTime,
  readExport,
} from './roster-export';
import { PersonnelState } from './shared';

type RecordRow = { createdAt?: string; tab?: string } & ExportReply; // 历史记录的名单类型
const props = defineProps<{
  allowed: string[]; // 可导出列
  conditions: string; // 获权筛选项名称
  download: boolean; // 独立下载资格
  query: DailyQuery; // 已提交的名册条件
  total: number; // 名单人数
}>();
const emit = defineEmits<{ refresh: [] }>();
const t = (key: string) => $t(`personnelRoster.${key}`); // 本卡词典
const selected = ref<string[]>([]); // 用户选择
const fields = computed(() => exportFields(props.allowed)); // 按线稿排序
const historyFailed = ref(false); // 历史读取失败可独立重试
const history = ref<RecordRow[]>([]); // 本人进度
const preview = shallowRef<Awaited<ReturnType<typeof exportPreview>>>(); // 获权预览
const previewFailure = ref(''); // 读预览失败
const blocked = computed(() =>
  preview.value?.partial.some((field) => selected.value.includes(field)),
); // 部分门店不可用
const busy = ref(false); // 防止重复操作
const unknown = ref(false); // 只可回查
const timeZone = ref<string>(); // 账套时区由本人历史记录下发
const now = ref(Date.now()); // 仅用于文件有效期
const tones = {
  ready: 'green',
  generating: 'blue',
  denied: 'red',
  failed: 'red',
  expired: 'default',
}; // 文件状态颜色
let historyId = 0; // 仅接受最后一次历史读取
let generation = 0; // 关闭后废弃迟到预览
let timer: ReturnType<typeof setInterval> | undefined; // 抽屉关闭即停止
const { roster } = usePersonnel(clear);
const [Drawer, drawer] = useVbenDrawer({ onOpenChange: toggle });
let command: ReturnType<typeof newCommand> | undefined; // 未知结果保留请求号

// 导出失败重试沿用原号，结果未知只向进度接口查证。
function newCommand() {
  return personnelCommand<DailyQuery, ExportReply>(
    (data) => roster.ExportDaily(data),
    async (requestId) => ({
      done: true,
      value: await roster.PersonnelExportProgress({ requestId }),
    }),
  );
}

// 只清除当前视图的显示信息，不中止已在后台运行的任务。
function toggle(open: boolean) {
  generation++;
  historyId++;
  clearInterval(timer);
  preview.value = undefined;
  history.value = [];
  if (!open) return;
  now.value = Date.now();
  timer = setInterval(() => {
    now.value = Date.now();
  }, 1000);
  if (!command)
    selected.value = fields.value.filter((field) => field !== 'phone');
  void prepare();
  void records();
}

// 历史只传本人模式，不携带他人的请求号、人员资料或名册条件。
async function records() {
  const id = ++historyId;
  historyFailed.value = false;
  try {
    const result = await roster.PersonnelExportProgress({ history: true });
    if (id !== historyId) return;
    const titles = new Map(
      history.value.map((row) => [row.requestId, row.tab]),
    );
    timeZone.value = result.timeZone;
    history.value = (result.items ?? []).map((item) => ({
      ...item,
      tab: historyTab(item) ?? titles.get(item.requestId),
    }));
  } catch (error) {
    if (id === historyId && personnelFailure(error) !== 'cancelled')
      historyFailed.value = true;
  }
}

// 旧记录缺少名单种类时只标为花名册，不猜测页签。
function historyTab(item: RecordRow) {
  return item.tab && dailyTabs.includes(item.tab) ? item.tab : undefined;
}

// 权限变化后清除抽屉、请求和记录。
function clear() {
  command = undefined;
  unknown.value = false;
  history.value = [];
  timeZone.value = undefined;
  selected.value = [];
  toggle(false);
  drawer.close();
}
onBeforeUnmount(() => toggle(false));
defineExpose({ clear, open: () => drawer.open() });

// 只取首页样例，关闭后忽略迟到结果。
async function prepare() {
  const id = ++generation;
  previewFailure.value = '';
  try {
    const result = await exportPreview(props.query, roster.ListDaily);
    if (id === generation) preview.value = result;
  } catch (error) {
    if (id !== generation) return;
    if (personnelFailure(error) === 409) return refresh();
    previewFailure.value = t('loadingError');
  }
}

// 旧快照不可再次使用，需重新加载和选列。
function refresh() {
  drawer.close();
  notification.warning({ message: t('changed') });
  emit('refresh');
}

// 选列校验与服务端受理使用同一份条件。
function validate() {
  if (unknown.value || selected.value.length > 0) return true;
  Modal.error({
    title: t('noColumn'),
    content: t('noColumnHelp'),
    okText: t('ok'),
  });
  return false;
}

// 结果不明时仅查询原申请，无需读取新选列。
function request() {
  if (unknown.value) return {};
  return exportInput(
    props.query,
    selected.value,
    fields.value,
    preview.value?.partial ?? [],
  );
}

// 防止重复点击生成文件。
async function submit() {
  if (busy.value || (!unknown.value && !preview.value)) return;
  if (!validate()) return;
  busy.value = true;
  try {
    const input = request();
    command ??= newCommand();
    const receipt = await command(input);
    save(receipt, props.query.tab ?? 'ACTIVE');
    command = undefined;
    unknown.value = false;
    await records();
  } catch (error) {
    failed(error);
  } finally {
    busy.value = false;
  }
}

// 网络超时禁止重新提交，已知失败提供重试。
function failed(error: unknown) {
  const code = personnelFailure(error);
  if (code === 'cancelled') return;
  if (code === 409) return refresh();
  if (code === 403 || code === 404) return unavailable();
  unknown.value = unknown.value || code === 'network' || code === 503;
  if (unknown.value) {
    notification.warning({ message: personnelMessage(error) });
    return;
  }
  Modal.confirm({
    title: t('exportError'),
    content: t('exportHelp'),
    cancelText: t('close'),
    okText: $t('personnel.retry'),
    onOk: submit,
  });
}

// 进度以服务端回执替换，不跨人员或账套存储。
function save(reply: ExportReply, tab?: string) {
  history.value = [
    {
      // 到期后删除旧版签发信息，避免手动刷新仍能找到下载依据。
      ...(reply.state === 'EXPIRED'
        ? {}
        : history.value.find((row) => row.requestId === reply.requestId)),
      ...reply,
      tab,
    },
    ...history.value.filter((row) => row.requestId !== reply.requestId),
  ];
}

// 下载按钮只在文件仍有效时显示。
function state(row: RecordRow) {
  return exportState(row, props.download, now.value);
}

// 回查原申请，不发起新导出。
async function check(row: RecordRow) {
  busy.value = true;
  try {
    save(
      await roster.PersonnelExportProgress({ requestId: row.requestId }),
      row.tab,
    );
  } catch (error) {
    const message = personnelMessage(error);
    if (message) notification.error({ message });
  } finally {
    busy.value = false;
  }
}

// 已过期或失败的记录必须重新按当前名单核对。
function again(row: RecordRow) {
  if (state(row) === 'denied') return unavailable();
  Modal.confirm({
    title: t(state(row) === 'expired' ? 'expiredHelp' : 'exportError'),
    content: t('againHelp'),
    okText: t('again'),
    cancelText: t('close'),
    onOk: submit,
  });
}

// 只提示重新查询，不下载旧文件。
function unavailable() {
  Modal.confirm({
    title: t('unavailable'),
    content: t('unavailableHelp'),
    okText: t('again'),
    cancelText: t('close'),
    onOk: () => {
      drawer.close();
      emit('refresh');
    },
  });
}

// 领取前查验原请求和文件签发版本，文件名不含个人信息。
async function downloadFile(row: RecordRow) {
  if (busy.value) return;
  busy.value = true;
  try {
    const stamp = generation; // 仅原抽屉可接收本次结果
    const file = await readExport(row, props.download, {
      progress: roster.PersonnelExportProgress,
      download: roster.DownloadPersonnelExport,
      current: () => stamp === generation,
      update: (latest) => save(latest, row.tab),
    });
    if (stamp === generation && file.content) downloadBytes(file.content);
  } catch (error) {
    downloadFailure(error);
  } finally {
    busy.value = false;
  }
}

// 区分文件到期、失权和普通读取失败。
function downloadFailure(error: unknown) {
  // 明确过期仅提示重新导出，不按撤权关闭整个历史。
  if (error instanceof Error && error.message === 'PER_EXPORT_EXPIRED') {
    notification.warning({ message: t('expiredHelp') });
    return;
  }
  const code = personnelFailure(error);
  if (code === 403 || code === 404 || code === 409) unavailable();
  else if (code !== 'cancelled')
    notification.error({ message: t('loadingError') });
}

// 即时释放临时文件地址，不缓存下载内容。
function downloadBytes(content: string) {
  const bytes = Uint8Array.from(atob(content), (c) => c.codePointAt(0) ?? 0);
  const link = document.createElement('a');
  link.download = t('file');
  link.href = URL.createObjectURL(new Blob([bytes]));
  try {
    link.click();
  } finally {
    URL.revokeObjectURL(link.href);
  }
}
</script>

<template>
  <Drawer class="w-[720px] max-w-full" :title="t('exportTitle')">
    <div class="space-y-6 p-2">
      <section>
        <h3>{{ t('summary') }}</h3>
        <dl class="summary grid grid-cols-[auto_1fr_auto_1fr]">
          <dt>{{ t('list') }}</dt>
          <dd>{{ t('title') }} · {{ t(query.tab || 'ACTIVE') }}</dd>
          <dt>{{ t('day') }}</dt>
          <dd>{{ query.day || t('today') }}</dd>
          <dt>{{ t('conditions') }}</dt>
          <dd>{{ conditions || t('none') }}</dd>
          <dt>{{ t('count') }}</dt>
          <dd>{{ $t('personnelRoster.people', { total }) }}</dd>
        </dl>
      </section>
      <!-- 不提供未经授权或禁止导出的字段。 -->
      <section>
        <div class="flex items-baseline justify-between">
          <h3>{{ t('select') }}</h3>
          <a-button type="link" @click="selected = [...fields]">
            {{ t('selectAll') }}
          </a-button>
        </div>
        <div class="grid grid-cols-2 gap-y-4 sm:grid-cols-4">
          <label
            v-for="field in fields"
            :key="field"
            class="flex items-center gap-2"
          >
            <input
              v-model="selected"
              class="accent-primary size-4"
              type="checkbox"
              :value="field"
            />
            {{ t(field) }}
          </label>
        </div>
        <PersonnelState
          v-if="!preview"
          :state="previewFailure ? 'failed' : 'loading'"
          :message="previewFailure"
          @retry="prepare"
        />
        <p
          v-if="preview?.partial.length"
          role="alert"
          class="text-destructive mt-3"
        >
          {{ t('partial') }}
        </p>
        <details v-if="preview?.rows.length" class="mt-3">
          <summary class="cursor-pointer">{{ t('preview') }}</summary>
          <div class="mt-2 max-h-36 overflow-auto">
            <p v-for="(item, i) in preview.rows" :key="i">
              {{ item.company }} {{ item.staffNo }}
            </p>
          </div>
        </details>
      </section>
      <!-- 记录只按原申请人的请求查进度，不保存文件内容。 -->
      <section>
        <h3>{{ t('history') }}</h3>
        <PersonnelState
          v-if="historyFailed"
          state="failed"
          :message="t('loadingError')"
          @retry="records"
        />
        <div class="overflow-auto">
          <table class="w-full whitespace-nowrap text-left text-[13px]">
            <thead class="bg-muted">
              <tr>
                <th
                  v-for="key in [
                    'time',
                    'content',
                    'count',
                    'state',
                    'expires',
                    'actions',
                  ]"
                  :key="key"
                >
                  {{ t(key) }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in history" :key="row.requestId">
                <td>
                  {{ exportTime(row.createdAt || row.generatedAt, timeZone) }}
                </td>
                <td>
                  {{ t('title')
                  }}<template v-if="row.tab"> · {{ t(row.tab) }}</template>
                </td>
                <td>{{ row.rows ?? '—' }}</td>
                <td>
                  <a-tag :color="tones[state(row)]">
                    {{ t(state(row) === 'failed' ? 'failure' : state(row)) }}
                  </a-tag>
                </td>
                <td>
                  {{
                    state(row) === 'ready'
                      ? exportTime(row.expiresAt, timeZone)
                      : '—'
                  }}
                </td>
                <td>
                  <a-button
                    v-if="state(row) === 'ready'"
                    type="link"
                    class="px-0"
                    :disabled="busy"
                    @click="downloadFile(row)"
                  >
                    {{ t('download') }}
                  </a-button>
                  <a-button
                    v-else-if="state(row) === 'generating'"
                    type="link"
                    class="px-0"
                    :disabled="busy"
                    @click="check(row)"
                  >
                    {{ t('check') }}
                  </a-button>
                  <a-button
                    v-else
                    type="link"
                    class="px-0"
                    :disabled="busy || unknown || !preview || blocked"
                    @click="again(row)"
                  >
                    {{
                      state(row) === 'failed'
                        ? $t('personnel.retry')
                        : t('again')
                    }}
                  </a-button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="text-muted-foreground mt-2 text-sm">{{ t('retention') }}</p>
      </section>
    </div>
    <template #footer>
      <a-space>
        <a-button @click="drawer.close()">{{ t('close') }}</a-button>
        <a-button
          type="primary"
          :loading="busy"
          :disabled="!unknown && (!preview || blocked)"
          @click="submit"
        >
          {{ unknown ? t('check') : t('export') }}
        </a-button>
      </a-space>
    </template>
  </Drawer>
</template>

<style scoped>
/* 预览摘要按两组名称和值排列。 */
h3 {
  margin-bottom: 14px;
  font-size: 16px;
  font-weight: 600;
}

.summary {
  border-top: 1px solid hsl(var(--border));
  border-left: 1px solid hsl(var(--border));
}

dt,
dd {
  padding: 9px 12px;
  margin: 0;
  overflow-wrap: anywhere;
  border-right: 1px solid hsl(var(--border));
  border-bottom: 1px solid hsl(var(--border));
}

dt,
th {
  background: hsl(var(--muted));
}

th,
td {
  padding: 8px;
  border-bottom: 1px solid hsl(var(--border));
}
</style>
