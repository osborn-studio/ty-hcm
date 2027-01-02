<script setup lang="ts">
// 今日：先做哪件、等我批准和处理的、等别人的。只列本人有权限看的现有单据，点了进原来的页面办。
import type { TodayItem } from './rows';
import type { BlockKey } from './source';

import { computed } from 'vue';
import { useRouter } from 'vue-router';

import { Button } from 'ant-design-vue';

import { OsNotice, OsPage, OsSlab, OsState } from '#/components/os';

import { orgDesk } from '../../workflow/entry';
import PeopleCard from './people-card.vue';
import PlainLink from './plain-link.vue';
import { pageOf } from './source';
import TodayGroup from './today-group.vue';
import { useOrgCount } from './use-org-count';
import { useToday } from './use-today';
import { aboutOf, headline, reasonOf, t, titleOf } from './words';

defineOptions({ name: 'Today' });
const router = useRouter();
const { denied, failed, load, loading, people, plan, rest, today, work } =
  useToday();
const orgCount = useOrgCount(); // 组织变更另外数，不加进标题的件数

// 每一块都没读到，和「没有事」是两回事。
const lost = computed(
  () => work.value.length > 0 && failed.value.length === work.value.length,
);
const whole = computed(
  () => failed.value.length === 0 && rest.value.length === 0,
);
const title = computed(() => {
  if (loading.value) return t('title.loading');
  if (denied.value) return t('title.denied');
  if (lost.value) return t('title.failed');
  // 只有组织变更等我时，不能说成没有事。
  if (orgCount.value && whole.value && plan.value.counts.mine === 0)
    return t('org.only');
  return headline(plan.value, whole.value, today.value);
});
const about = computed(() =>
  loading.value || denied.value || lost.value
    ? undefined
    : aboutOf(plan.value, today.value),
);

// 蓝块那件不在组里重复，空的组不出现。
const groups = computed(() => {
  const { approve, todo, wait } = plan.value;
  return [
    { items: approve, key: 'approve', title: t('group.approve') },
    { items: todo, key: 'todo', title: t('group.todo') },
    { items: wait, key: 'wait', title: t('group.wait') },
  ].filter((group) => group.items.length > 0);
});

/** 进入现有页面里对应的单据。 */
function open(item: TodayItem) {
  void router.push(item.to);
}

/** 重读没读到的各块。 */
function reload() {
  for (const key of failed.value) void load(key);
}

/** 块的名字。 */
function nameOf(key: BlockKey) {
  return t(`block.${key}`);
}
</script>
<template>
  <OsPage :description="about" :title="title">
    <template v-if="people && people.phase !== 'denied'" #aside>
      <PeopleCard :block="people" @retry="load('people')" />
    </template>
    <!-- 组织变更在另一页办，这里只提一句。数不出来就不提。 -->
    <p v-if="orgCount" class="today-rest">
      <PlainLink data-testid="today-org" :to="{ name: orgDesk }">
        {{ t('org.go', { n: orgCount }) }}
      </PlainLink>
    </p>
    <OsState v-if="loading" kind="loading" />
    <OsState v-else-if="denied" kind="denied" />
    <!-- 全都没读到时只说一次，一起重读。 -->
    <OsState v-else-if="lost" kind="failed" :title="t('all')" @retry="reload" />
    <template v-else>
      <!-- 哪块没读到就说哪块，别的照常显示。 -->
      <OsNotice v-for="key in failed" :key="key" kind="bad">
        {{ t('partly', { name: nameOf(key) }) }}
        <template #action>
          <Button
            :data-testid="`today-retry-${key}`"
            size="small"
            @click="load(key)"
          >
            {{ t('retry', { name: nameOf(key) }) }}
          </Button>
        </template>
      </OsNotice>
      <OsSlab
        v-if="plan.first"
        :eyebrow="t('first')"
        :reason="reasonOf(plan.first, today)"
        :title="titleOf(plan.first.item)"
      >
        <Button
          class="today-first"
          data-testid="today-first"
          type="primary"
          @click="open(plan.first.item)"
        >
          {{ t(`go.${plan.first.item.task}`) }}
        </Button>
      </OsSlab>
      <!-- 有在等别人的单据时，标题已经说清，不再放空白说明。 -->
      <OsState
        v-else-if="plan.wait.length === 0"
        kind="empty"
        :title="t('empty')"
      />
      <TodayGroup
        v-for="group in groups"
        :key="group.key"
        :data-testid="`today-${group.key}`"
        :items="group.items"
        :title="group.title"
        :today="today"
        @open="open"
      />
      <!-- 单据太多时说明还差几件，给出看全部的去处。 -->
      <p v-for="{ count, key } in rest" :key="key" class="today-rest">
        {{ t('rest', { n: count, name: nameOf(key) }) }}
        <PlainLink :to="{ name: pageOf[key] }">
          {{ t('restGo', { name: nameOf(key) }) }}
        </PlainLink>
      </p>
    </template>
  </OsPage>
</template>
<style scoped>
/* 手机上蓝块的按钮占满一行，单手好点。 */
.today-first {
  @media (width <= 760px) {
    width: 100%;
  }
}

.today-rest {
  margin: 0;
  color: var(--os-ink-2);
}
</style>
