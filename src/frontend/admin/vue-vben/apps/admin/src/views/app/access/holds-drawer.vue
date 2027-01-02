<script setup lang="ts">
// 待核授权清单，核准和放弃都在同一抽屉内确认。能否核准最终由服务端判断。
import type { HoldSession } from './hold-session';
import type { HoldView } from './hold-view';

import type { GrantHoldDecision } from '#/api/composables/grant-holds';

import { computed, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, message } from 'ant-design-vue';

import { OsNotice, OsState } from '#/components/os';

import HoldApproval from './hold-approval.vue';
import { messages } from './hold-messages';
import HoldScope from './hold-scope.vue';
import { holdBlocks } from './hold-view';
import ReviewDrawer from './review-drawer.vue';

defineOptions({ name: 'HoldsDrawer' });
const props = defineProps<{ actor: number; session: HoldSession }>();
const emit = defineEmits<{ close: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
// 入口持有会话，这里只发起读取和办理。
const session = computed(() => props.session);
const active = ref<{ id: string; kind: 'approve' | 'drop' }>();
const shell = ref<InstanceType<typeof ReviewDrawer>>();
const current = computed(() =>
  session.value.rows.find((row) => row.id === active.value?.id),
);

// 填过核准依据，或提交后还没收到结果时，离开前先问一次。
const approval = ref<InstanceType<typeof HoldApproval>>();
const unknown = computed(() => session.value.issue === 'retry');

// 清单重新读取后，旧的填写和确认全部作废。
watch(
  () => session.value.rows,
  () => {
    active.value = undefined;
  },
);

// 切换清单和办理页后，焦点回到抽屉顶部，键盘和读屏从头开始。
watch(active, () => shell.value?.top());

// 核准前再核对一次本人身份和名称，按钮以外的触发同样受限。
function start(kind: 'approve' | 'drop', row: HoldView) {
  if (session.value.busy) return;
  if (kind === 'approve' && holdBlocks(row, props.actor).length > 0) return;
  session.value.issue = '';
  active.value = { id: row.id, kind };
}
function back() {
  session.value.issue = '';
  active.value = undefined;
}

// 只有服务端确认办结才提示成功。
async function approve(decision: GrantHoldDecision) {
  if (await session.value.approve(decision)) message.success(t('approved'));
}
async function drop(row: HoldView) {
  if (await session.value.drop(row.id)) message.success(t('dropped'));
}

const issueKind = computed(() =>
  ['changed', 'switched'].includes(session.value.issue) ? 'warn' : 'bad',
);
</script>
<template>
  <ReviewDrawer
    ref="shell"
    name="holds"
    :busy="session.busy"
    :changed="!!approval?.dirty"
    :note="t('note')"
    :reading="session.loading"
    :refresh-text="t('refresh')"
    :title="t('holds')"
    :unknown="unknown"
    @close="emit('close')"
    @refresh="session.open()"
  >
    <OsState v-if="session.loading" kind="loading" />
    <!-- 核准的填写和确认，结果提示放在页脚上方。 -->
    <HoldApproval
      v-if="current && active?.kind === 'approve'"
      :key="current.id"
      ref="approval"
      :row="current"
      :busy="session.busy"
      :issue="session.issue"
      @back="shell?.leave(back)"
      @submit="approve"
    >
      <OsNotice
        v-if="session.issue"
        class="holds-issue"
        data-testid="holds-issue"
        :kind="issueKind"
        role="alert"
      >
        {{ t(session.issue) }}
      </OsNotice>
    </HoldApproval>
    <!-- 放弃不可恢复，必须看到后果再确认。 -->
    <section
      v-else-if="current"
      data-testid="hold-drop-review"
      class="access-block"
    >
      <h3>{{ t('drop') }}</h3>
      <OsNotice kind="warn">{{ t('dropNote') }}</OsNotice>
      <div class="access-box holds-issue"><HoldScope :row="current" /></div>
      <OsNotice
        v-if="session.issue"
        class="holds-issue"
        data-testid="holds-issue"
        :kind="issueKind"
        role="alert"
      >
        {{ t(session.issue) }}
      </OsNotice>
      <!-- 没有收到结果时只能按原请求重试。 -->
      <footer class="access-actions">
        <Button
          data-testid="hold-back"
          :disabled="session.busy || unknown"
          @click="back"
        >
          {{ t('back') }}
        </Button>
        <Button
          danger
          data-testid="hold-drop-confirm"
          type="primary"
          :loading="session.busy"
          @click="drop(current)"
        >
          {{ t(unknown ? 'retryButton' : 'confirmDrop') }}
        </Button>
      </footer>
    </section>
    <!-- 清单，读取失败时不显示“没有待核”。 -->
    <template v-else>
      <OsNotice
        v-if="session.issue"
        data-testid="holds-issue"
        :kind="issueKind"
        role="alert"
      >
        {{ t(session.issue) }}
      </OsNotice>
      <OsState
        v-if="
          session.rows.length === 0 &&
          !session.loading &&
          (!session.issue || session.issue === 'changed')
        "
        data-testid="holds-empty"
        kind="empty"
        :title="t('empty')"
      />
      <article
        v-for="row in session.rows"
        :key="row.id"
        class="access-box holds-row"
        data-testid="hold-row"
      >
        <HoldScope :row="row" />
        <!-- 不能核准时逐条说明原因，放弃不受影响。 -->
        <OsNotice
          v-for="reason in holdBlocks(row, actor)"
          :key="reason"
          kind="warn"
        >
          {{ t(reason) }}
        </OsNotice>
        <div class="holds-buttons">
          <Button danger data-testid="hold-drop" @click="start('drop', row)">
            {{ t('drop') }}
          </Button>
          <Button
            data-testid="hold-approve"
            type="primary"
            :disabled="holdBlocks(row, actor).length > 0"
            @click="start('approve', row)"
          >
            {{ t('approve') }}
          </Button>
        </div>
      </article>
    </template>
  </ReviewDrawer>
</template>
<style scoped src="./access.css"></style>
<style scoped>
.holds-row {
  display: grid;
  gap: var(--os-s3);
}

.holds-issue {
  margin-top: var(--os-s4);
}

.holds-buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}
</style>
