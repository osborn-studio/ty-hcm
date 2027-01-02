<script setup lang="ts">
// 按姓名或工号找员工。不能选的人也列出来，并写明为什么。
import type { LinkDraft } from './link-draft';

import type { LinkPerson, LinkSource } from '#/api/composables/person-links';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Input, Pagination, Radio, RadioGroup } from 'ant-design-vue';

import { OsNotice, OsSegment, OsState } from '#/components/os';

import { placeText } from './form';
import { PEOPLE_SIZE } from './link-draft';
import { messages } from './messages';

const props = defineProps<{ draft: LinkDraft }>();
const { t } = useI18n({ messages, useScope: 'local' });
const draft = computed(() => props.draft);
const sources = computed(() => [
  { label: t('roster'), value: 'ROSTER' as LinkSource },
  { label: t('list'), value: 'LIST' as LinkSource },
]);

// 单选用所在位置区分，选择凭据不写进页面。
const chosen = computed(() =>
  draft.value.people.findIndex(
    ({ ref }) => !!ref && ref === draft.value.picked?.ref,
  ),
);
function choose(value: number) {
  const person = draft.value.people[value];
  if (person) draft.value.pick(person);
}

// 工号、门店和岗位写在姓名下面。
function detail(person: LinkPerson) {
  const no = person.staffNo && t('staffNo', { no: person.staffNo });
  return [no, placeText(person) || t('noPlace')].filter(Boolean).join(' · ');
}

// 没有给原因但又不能选的，按选择已失效处理。
function blockText(person: LinkPerson) {
  if (person.selectable) return '';
  const key = `blocked.${person.blocked}`;
  const text = t(key);
  return text === key ? t('unread') : text;
}
// 没有花名册范围时，给出另一个来源。
const scoped = computed(
  () =>
    draft.value.missed === 'submit.PERSON_LINK_ROSTER' &&
    draft.value.source === 'ROSTER',
);
</script>
<template>
  <section class="access-block people">
    <h3>{{ t('find') }}</h3>
    <OsSegment
      :label="t('from')"
      :model-value="draft.source"
      :options="sources"
      @update:model-value="draft.from($event)"
    />
    <!-- 条件只在点查找或按回车时提交。 -->
    <div class="people-search">
      <label class="access-field">
        <span>{{ t('query') }}</span>
        <Input
          v-model:value="draft.query"
          autocomplete="off"
          data-testid="link-query"
          :maxlength="120"
          @press-enter="draft.find()"
        />
      </label>
      <!-- 查找时按钮转圈，避免重复点。 -->
      <Button
        data-testid="link-search"
        :loading="draft.searching"
        @click="draft.find()"
      >
        {{ t('search') }}
      </Button>
    </div>
    <OsState v-if="draft.searching" kind="loading" />
    <OsNotice
      v-else-if="draft.missed"
      data-testid="link-people-issue"
      kind="bad"
    >
      {{ t(draft.missed) }}
      <!-- 没有花名册范围也能从核准名单里找。 -->
      <template v-if="scoped" #action>
        <Button data-testid="link-use-list" @click="draft.from('LIST')">
          {{ t('useList') }}
        </Button>
      </template>
    </OsNotice>
    <OsState
      v-else-if="draft.people.length === 0"
      data-testid="link-people-empty"
      kind="empty"
      :title="t('noPeople')"
    />
    <!-- 一行一人，整行都能点。 -->
    <RadioGroup
      v-else
      :aria-label="t('people')"
      class="people-list"
      :value="chosen"
      @update:value="choose"
    >
      <ul>
        <li
          v-for="(person, n) in draft.people"
          :key="n"
          data-testid="link-person"
        >
          <!-- 不能选的照样列出来，原因写在最后一行。 -->
          <Radio :disabled="!person.selectable" :value="n">
            <strong>{{ person.name || t('noName') }}</strong>
            <span class="access-hint">{{ detail(person) }}</span>
            <span v-if="!person.selectable" class="people-blocked">
              {{ blockText(person) }}
            </span>
          </Radio>
        </li>
      </ul>
    </RadioGroup>
    <!-- 一页放得下时不出现翻页。 -->
    <Pagination
      v-if="draft.found > PEOPLE_SIZE"
      :current="draft.page"
      :page-size="PEOPLE_SIZE"
      :show-size-changer="false"
      :total="draft.found"
      @change="draft.find($event)"
    />
  </section>
</template>
<style scoped src="../access/access.css"></style>
<style scoped>
.people {
  display: grid;
  gap: var(--os-s3);
}

.people > h3 {
  margin: 0;
}

/* 输入框占满，按钮保持原宽，底边对齐。 */
.people-search {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: var(--os-s2);
  align-items: end;
}

/* 一行一人，去掉默认的圆点和缩进。 */
.people-list {
  display: block;
}

.people-list ul {
  display: grid;
  gap: var(--os-s2);
  padding: 0;
  margin: 0;
  list-style: none;
}

/* 选中的用浅蓝底，不能选的变淡但原因照样看得清。 */
.people-list :deep(label) {
  display: flex;
  align-items: flex-start;
  min-height: var(--os-ctl);
  padding: var(--os-s2) var(--os-s3);
  margin: 0;
  overflow-wrap: anywhere;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);

  &:has(:checked) {
    background: var(--os-selected);
    border-color: var(--os-action);
  }

  &:has(:disabled) {
    background: var(--os-sunken);
    border-color: var(--os-line);
  }
}

/* 姓名一行，工号和门店一行，原因再一行。 */
.people-list strong {
  font-weight: var(--os-w-bold);
}

.people-list .access-hint,
.people-blocked {
  display: block;
}

.people-blocked {
  font-size: var(--os-t-sm);
  color: var(--os-ink);
}
</style>
