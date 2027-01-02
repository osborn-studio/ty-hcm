<script setup lang="ts">
import type { Decision } from './link-decision.vue';
// 待核对应清单。能做什么只看接口给的三项，页面不自己判断身份。
import type { LinkSession } from './link-session';

import type { LinkView, PersonLink } from '#/api/composables/person-links';

import { computed, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, message, Pagination } from 'ant-design-vue';

import { OsNotice, OsSegment, OsState } from '#/components/os';

import ReviewDrawer from '../access/review-drawer.vue';
import LinkDecision from './link-decision.vue';
import LinkFacts from './link-facts.vue';
import { PAGE_SIZE } from './link-session';
import { messages } from './messages';

defineOptions({ name: 'LinksDrawer' });
const props = defineProps<{ session: LinkSession }>();
const emit = defineEmits<{ close: [] }>();
const { t } = useI18n({ messages, useScope: 'local' });
// 入口持有会话，这里只发起读取和办理。
const session = computed(() => props.session);
const active = ref<{ id?: string; kind: Decision }>();
const shell = ref<InstanceType<typeof ReviewDrawer>>();
const decision = ref<InstanceType<typeof LinkDecision>>();
const current = computed(() =>
  session.value.rows.find((row) => row.id === active.value?.id),
);
const unknown = computed(() => session.value.issue === 'retry');

// 清单重新读取后，旧的填写和确认全部作废。
watch(
  () => session.value.rows,
  () => {
    active.value = undefined;
  },
);
// 切换清单和办理页后，焦点回到抽屉顶部。
watch(active, () => shell.value?.top());

// 每种办理对应接口给的一项。
const allowed = {
  approve: 'canApprove',
  return: 'canReturn',
  withdraw: 'canWithdraw',
} as const;
// 待核视图写数量，已处理的总数没有用处，不写。
const views = computed(() => [
  { count: session.value.total, label: t('open'), value: 'OPEN' as LinkView },
  { label: t('done'), value: 'DONE' as LinkView },
]);

// 按钮以外的触发同样受限。
function start(kind: Decision, row: PersonLink) {
  if (session.value.busy || !row[allowed[kind]]) return;
  session.value.issue = '';
  active.value = { id: row.id, kind };
}
function back() {
  session.value.issue = '';
  active.value = undefined;
}

// 只有服务端确认办成才提示成功。
async function submit(input: { accepted: boolean; reason: string }) {
  const row = current.value;
  const kind = active.value?.kind;
  if (!row || !kind) return;
  const calls = {
    approve: () => session.value.approve(row, input.accepted),
    return: () => session.value.return(row, input.reason),
    withdraw: () => session.value.withdraw(row),
  };
  // 提示写明办成了什么。
  const texts = {
    approve: 'approved',
    return: 'returned',
    withdraw: 'withdrawn',
  };
  // 失败的说明由会话给出，留在原处。
  if (await calls[kind]()) message.success(t(texts[kind]));
}

// 自己提交的单独说明，其余用接口给的原因。
function blockText(row: PersonLink) {
  if (session.value.view === 'DONE' || row.canApprove) return '';
  if (row.canWithdraw) return t('mine');
  return row.blocked ? t(`reason.${row.blocked}`) : '';
}

// 读过新清单的，说明后面补一句已重新读取。
const issueText = computed(() => {
  const { issue, rows } = session.value;
  const stale = issue === 'changed' || issue.startsWith('reason.');
  return stale && !current.value && rows.length > 0
    ? `${t(issue)} ${t('reloaded')}`
    : t(issue);
});
const issueKind = computed(() =>
  ['changed', 'switched'].includes(session.value.issue) ? 'warn' : 'bad',
);
</script>
<template>
  <ReviewDrawer
    ref="shell"
    name="links"
    :busy="session.busy"
    :changed="!!decision?.dirty"
    :note="t('note')"
    :reading="session.loading"
    :refresh-text="t('refresh')"
    :title="t('links')"
    :unknown="unknown"
    @close="emit('close')"
    @refresh="session.open()"
  >
    <!-- 办理时先不切换视图，免得丢掉填的内容。 -->
    <OsSegment
      v-if="!current"
      :label="t('view')"
      :model-value="session.view"
      :options="views"
      @update:model-value="session.look($event)"
    />
    <OsState v-if="session.loading" kind="loading" />
    <!-- 确认页换一份或换一种办理时重新建，不沿用上次填的。 -->
    <LinkDecision
      v-if="current && active"
      :key="`${active.kind} ${current.id}`"
      ref="decision"
      :busy="session.busy"
      :issue="session.issue"
      :kind="active.kind"
      :row="current"
      @back="shell?.leave(back)"
      @submit="submit"
    >
      <!-- 提交结果放在确认按钮上方。 -->
      <OsNotice
        v-if="session.issue"
        data-testid="links-issue"
        :kind="issueKind"
        role="alert"
      >
        {{ issueText }}
      </OsNotice>
    </LinkDecision>
    <!-- 清单，读取失败时不显示“没有待核”。 -->
    <template v-else>
      <OsNotice
        v-if="session.issue"
        data-testid="links-issue"
        :kind="issueKind"
        role="alert"
      >
        {{ issueText }}
      </OsNotice>
      <OsState
        v-if="session.ready && session.rows.length === 0"
        data-testid="links-empty"
        kind="empty"
        :title="t(session.view === 'DONE' ? 'emptyDone' : 'empty')"
      />
      <article
        v-for="row in session.rows"
        :key="row.id"
        class="access-box links-row"
        data-testid="link-row"
      >
        <LinkFacts :row="row" />
        <!-- 不能通过的写明原因。 -->
        <OsNotice v-if="blockText(row)">{{ blockText(row) }}</OsNotice>
        <!-- 一份申请只有一个主按钮，接口没有给的不出现。 -->
        <div
          v-if="row.canWithdraw || row.canReturn || row.canApprove"
          class="links-buttons"
        >
          <Button
            v-if="row.canWithdraw"
            data-testid="link-withdraw"
            @click="start('withdraw', row)"
          >
            {{ t('withdraw') }}
          </Button>
          <Button
            v-if="row.canReturn"
            data-testid="link-return"
            @click="start('return', row)"
          >
            {{ t('return') }}
          </Button>
          <!-- 主按钮放在最右边。 -->
          <Button
            v-if="row.canApprove"
            data-testid="link-approve"
            type="primary"
            @click="start('approve', row)"
          >
            {{ t('approve') }}
          </Button>
        </div>
      </article>
      <!-- 一页放得下时不出现翻页。 -->
      <Pagination
        v-if="session.size > PAGE_SIZE"
        :current="session.page"
        :page-size="PAGE_SIZE"
        :show-size-changer="false"
        :total="session.size"
        @change="session.turn($event)"
      />
    </template>
  </ReviewDrawer>
</template>
<style scoped src="../access/access.css"></style>
<style scoped>
.links-row {
  display: grid;
  gap: var(--os-s3);
}

/* 按钮靠右，放不下时换行。 */
.links-buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  justify-content: flex-end;
}
</style>
