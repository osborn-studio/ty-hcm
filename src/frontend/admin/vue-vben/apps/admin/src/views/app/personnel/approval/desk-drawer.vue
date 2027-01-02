<script setup lang="ts">
import type { Tab, Ticket } from './desk';
// 各业务面板只在抽屉打开期间存在，关闭即销毁原件和填写内容。
import type { Pair } from './pair';

import { computed, ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import OsNotice from '../../../../components/os/os-notice.vue';
import { blockedText } from '../../workbench/pending/blocked/labels';
import { PersonnelTag } from '../shared';
import DecisionBar from './decision-bar.vue';
import { deskTime } from './desk';
import Fields from './fields.vue';
import { t } from './labels';
import { panelFor, specificMatter } from './registry';

const props = defineProps<{ tab: Tab; zone: string }>();
const emit = defineEmits<{ refresh: [] }>();
const row = shallowRef<Ticket>(); // 仅保存本次选择
const pair = shallowRef<Pair>(); // 当前双档核对，关闭即清理
const current = shallowRef<Ticket>(); // 详情核准的最新动作
const ready = ref(false); // 必看资料是否已齐备
const conflict = ref(''); // 并发冲突必须重读
const locked = ref(false); // 在途或正在回查
// 抽屉与列表使用同一事项，已办确认前也能看清是在拆回。
const matter = computed(() => row.value && specificMatter(row.value));
const panel = computed(() => row.value && panelFor(props.tab, row.value));
const [Drawer, drawer] = useVbenDrawer({
  footer: false,
  onBeforeClose: () => !locked.value,
  onOpenChange(visible) {
    if (!visible) row.value = undefined;
    current.value = undefined;
    pair.value = undefined;
  },
});

// 每次重新打开按本行重新授权读取。
function open(ticket: Ticket) {
  row.value = ticket;
  current.value = undefined;
  pair.value = undefined;
  ready.value = false;
  conflict.value = '';
  locked.value = false;
  drawer.open();
}

// 仅透传本地翻译的提示，名单分组受理失败不当作整批失败。
function showConflict(message?: string) {
  conflict.value = message || t('conflict');
}

// 撤权和离开页面立即清理。
function close() {
  locked.value = false;
  row.value = undefined;
  current.value = undefined;
  pair.value = undefined;
  drawer.close();
}

// 成功或冲突后的列表重查。
function refresh() {
  close();
  emit('refresh');
}
defineExpose({ open, close });
</script>

<template>
  <Drawer
    :class="
      row?.kind === 'OPENING' ? 'w-[min(95vw,1440px)]' : 'w-[720px] max-w-full'
    "
    :title="
      tab === 'blocked'
        ? blockedText('drawer')
        : t(tab === 'pending' ? 'drawer' : 'detail')
    "
  >
    <div v-if="row" class="desk-drawer">
      <!-- 已被别人处理时只留重新读取，出现时立即读出。 -->
      <OsNotice v-if="conflict" kind="warn" role="alert">
        {{ conflict }}
        <template #action>
          <a-button type="primary" @click="refresh">
            {{ t('latest') }}
          </a-button>
        </template>
      </OsNotice>
      <template v-else>
        <!-- 接收店只读专用面板的四项，不拼接提交人或原经办信息。 -->
        <header class="desk-drawer-head">
          <h2>{{ matter ? t(matter) : row.title }}</h2>
          <PersonnelTag v-if="row.progress" :value="row.progress" />
          <span
            v-if="row.requiredAction !== '确认接收'"
            class="desk-drawer-from"
          >
            {{ row.submitter }} {{ deskTime(row.submittedAt, zone) }}
          </span>
        </header>
        <component
          :is="panel.panel"
          v-if="panel"
          :row="row"
          :zone="zone"
          @ready="ready = $event"
          @ticket="current = $event"
          @pair="pair = $event"
          @close="close"
          @done="refresh"
          @locked="locked = $event"
          @conflict="showConflict"
        />
        <!-- 经办及历史单据限于本人可见信息。 -->
        <Fields
          v-else
          :values="{
            employeeName: row.employeeName,
            staffNo: row.staffNo,
            store: row.storeName,
            position: row.positionName,
            content: row.content,
            effectiveOn: row.effectiveOn,
            waiting: row.waiting,
            situation: row.situation,
            decision: row.decision,
            handledAt: deskTime(row.handledAt, zone),
            opinion: row.opinion,
          }"
        />
        <OsNotice v-if="tab !== 'pending' && matter === 'SPLIT'">
          {{ t('splitResult') }}
        </OsNotice>
        <DecisionBar
          v-if="tab === 'mine' || tab === 'handled' || (panel && !panel.review)"
          :row="current ?? row"
          :tab="tab"
          :ready="ready"
          :pair="pair"
          @locked="locked = $event"
          @conflict="showConflict"
          @done="refresh"
        />
      </template>
    </div>
  </Drawer>
</template>

<style scoped>
.desk-drawer {
  display: flex;
  flex-direction: column;
  gap: var(--os-s5);
}

.desk-drawer-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s1) var(--os-s3);
  align-items: center;
}

.desk-drawer-head h2 {
  margin: 0;
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
}

/* 提交人和时间在电脑上靠右，手机上另起一行。 */
.desk-drawer-from {
  margin-left: auto;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    flex-basis: 100%;
    margin-left: 0;
  }
}
</style>
