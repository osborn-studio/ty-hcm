<script setup lang="ts">
// 入职详情：谁、哪个岗位、哪天到岗，走到哪一步，缺什么，轮到谁。
// 只用原单经办用途下发的内容，原件按次查阅。
import type { Detail } from './issue';
import type { EntryRow } from './list';

import {
  computed,
  onMounted,
  ref,
  shallowRef,
  useTemplateRef,
  watch,
} from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { personnelMessage, usePersonnel } from '#/api';
import { PersonnelHistory, PersonnelState } from '#/views/app/personnel/shared';

import OsNotice from '../../../components/os/os-notice.vue';
import OsPage from '../../../components/os/os-page.vue';
import OsSteps from '../../../components/os/os-steps.vue';
import EntryAside from './entry-aside.vue';
import EntryMaterials from './entry-materials.vue';
import {
  checklist,
  entryPosition,
  entrySteps,
  missingItems,
  splitActions,
} from './entry-progress';
import { label, waitingText } from './presentation';
import { verificationTime } from './verify/display';

const props = defineProps<{
  allow: (row: EntryRow) => string[]; // 这一行现在能办的动作
  drawer?: boolean; // 从发起抽屉里看原单时用侧栏，只看不办
  row: EntryRow; // 只用原单定位和获权字段
  version: number; // 清单每重读一次加一
}>();
const emit = defineEmits<{
  act: [action: string, row: EntryRow];
  close: [];
}>();
const api = usePersonnel();
const result = shallowRef<Partial<Detail>>({}); // 详情
const failure = ref(''); // 读取错误
const state = ref<'failed' | 'loading' | 'ready'>('loading');
const page = useTemplateRef<HTMLElement>('page'); // 打开后焦点进入这里
let sequence = 0; // 丢弃迟到的读取
const [Drawer, side] = useVbenDrawer({
  onOpenChange(open) {
    if (!open) emit('close');
  },
});

// 办理后以刚读到的进度为准，读到之前用清单上的。
const progress = computed(() => result.value.progress || props.row.progress);
const waiting = computed(() =>
  waitingText(result.value.waiting || props.row.waiting),
);
// 进度已经变了，清单上的旧说明和旧缺项就不能再用。
const situation = computed(() =>
  progress.value === props.row.progress ? props.row.situation : undefined,
);
const position = computed(() =>
  entryPosition(result.value.stage, props.row.tab),
);
const cancelled = computed(() => progress.value === '已取消');
const records = computed(
  () =>
    result.value.records?.map((record) => ({
      // 经办详情和核验页使用同一份公司时区与分钟格式。
      at: verificationTime(record.at, result.value.zone),
      actor: record.handler,
      action: record.action,
    })) ?? [],
);
const steps = computed(() =>
  position.value === undefined
    ? []
    : entrySteps(position.value, {
        day: props.row.effectiveOn,
        records: records.value,
        waiting: waiting.value,
      }),
);
const rows = computed(() =>
  checklist(position.value, missingItems(situation.value)),
);
const actions = computed(() => splitActions(props.allow(props.row)));

// 没有姓名权限时只写单据名。
const title = computed(() => {
  const name = props.row.employeeName;
  return name ? $t('osEntry.detail.title', { name }) : label('caseDetail');
});
const description = computed(() => {
  const { effectiveOn: day, positionName, storeName } = props.row;
  const place = [storeName, positionName].filter(Boolean).join(' · ');
  const arrive = day ? $t('osEntry.detail.arrive', { day }) : '';
  return [place, arrive].filter(Boolean).join($t('osEntry.detail.join'));
});

// 原单状态变化后仍须重新按权读取，失败时不留旧内容。
async function read() {
  const ticket = ++sequence;
  if (state.value === 'failed') state.value = 'loading';
  try {
    const reply = await api.verify.ReadEntryVerification({
      caseId: props.row.caseId,
      purpose: 'DETAIL',
    });
    if (ticket !== sequence) return;
    result.value = reply;
    state.value = 'ready';
  } catch (error) {
    if (ticket !== sequence) return;
    result.value = {};
    failure.value = personnelMessage(error, 'failed');
    state.value = 'failed';
  }
}

// 办理完清单会重读，详情跟着换成最新的。
watch(() => props.version, read);
onMounted(() => {
  if (props.drawer) side.open();
  else page.value?.focus();
  void read();
});
</script>

<template>
  <Drawer
    v-if="drawer"
    :title="title"
    class="w-full max-w-[780px]"
    :footer="false"
  >
    <PersonnelState :state="state" :message="failure" @retry="read">
      <div class="entry-detail-stack">
        <OsNotice v-if="cancelled">
          {{ $t('osEntry.detail.cancelled') }}
        </OsNotice>
        <OsSteps
          v-else-if="steps.length > 0"
          :label="$t('osEntry.detail.steps')"
          :steps="steps"
        />
        <EntryAside
          v-bind="{ detail: result, progress, row, situation, waiting }"
        />
        <EntryMaterials
          v-bind="{ caseId: row.caseId, detail: result, position, rows }"
        />
        <PersonnelHistory v-if="records.length > 0" :rows="records" />
      </div>
    </PersonnelState>
  </Drawer>
  <section
    v-else
    ref="page"
    :aria-label="label('caseDetail')"
    class="entry-detail"
    tabindex="-1"
  >
    <OsPage
      :back="$t('osEntry.detail.back')"
      :description="description"
      :title="title"
      @back="emit('close')"
    >
      <!-- 每一项来自当前行，轮到别人时没有主按钮。 -->
      <template #actions>
        <a-button
          v-for="action in actions.others"
          :key="action"
          :danger="['DELETE', 'CANCEL', 'TERMINATE'].includes(action)"
          @click="emit('act', action, row)"
        >
          {{ label(action) }}
        </a-button>
        <a-button
          v-if="actions.primary"
          type="primary"
          @click="emit('act', actions.primary, row)"
        >
          {{ label(actions.primary) }}
        </a-button>
      </template>
      <template #top>
        <OsNotice v-if="cancelled" class="entry-detail-top">
          {{ $t('osEntry.detail.cancelled') }}
        </OsNotice>
        <OsSteps
          v-else-if="steps.length > 0"
          class="entry-detail-top"
          :label="$t('osEntry.detail.steps')"
          :steps="steps"
        />
      </template>
      <PersonnelState :state="state" :message="failure" @retry="read">
        <EntryMaterials
          v-bind="{ caseId: row.caseId, detail: result, position, rows }"
        />
      </PersonnelState>
      <template #aside>
        <EntryAside
          v-bind="{ detail: result, progress, row, situation, waiting }"
        />
        <div v-if="records.length > 0" class="entry-detail-card">
          <PersonnelHistory :rows="records" />
        </div>
      </template>
    </OsPage>
  </section>
</template>

<style scoped>
/* 焦点只用来告诉读屏换了页面，整页不画焦点框。 */
.entry-detail {
  outline: none;
}

.entry-detail-top {
  margin-bottom: var(--os-s4);
}

.entry-detail-stack {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}

/* 办理记录自带标题，外面补上和其他卡片一样的底。 */
.entry-detail-card {
  padding: var(--os-s4) 20px;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}
</style>
