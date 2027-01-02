<script setup lang="ts">
// 入职资料：交了什么、缺什么，下面是仍保留的原件和已清除的项目。
import type { CheckRow, MissingItem } from './entry-progress';
import type { Detail } from './issue';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { usePersonnel } from '#/api';
import { PersonnelPhoto } from '#/views/app/personnel/shared';

import OsCard from '../../../components/os/os-card.vue';
import OsFacts from '../../../components/os/os-facts.vue';
import OsList from '../../../components/os/os-list.vue';
import OsRow from '../../../components/os/os-row.vue';
import OsStatus from '../../../components/os/os-status.vue';
import { entryLabel, entryValue } from '../my-entry/shared/labels';
import EntryMasked from './entry-masked.vue';
import { clearedFields, retainedEntry, returnNotes } from './list';
import { label } from './presentation';

const props = defineProps<{
  caseId?: string; // 原单定位，查看原件时用
  detail: Partial<Detail>; // 本次读到的详情
  position?: number; // 停在第几步，取消的单子没有
  rows: CheckRow[]; // 已交和缺的分组
}>();
const api = usePersonnel();
const retained = computed(() => retainedEntry(props.detail, props.caseId)); // 只读原单允许的证卡
const cleared = computed(() => clearedFields(props.detail.cleared)); // 清除后不再读取旧原件
const notes = computed(() => returnNotes(props.detail.reasons)); // 仅当前可见的退回说明
const facts = computed(() =>
  retained.value.fields.map(({ field, item, tail, value }) => ({
    item, // 遮住的项目才有
    key: field,
    label: entryLabel(field),
    tail,
    value: item ? '' : entryValue(field, value),
  })),
);
const hidden = computed(() => facts.value.filter((fact) => fact.item)); // 默认遮住的证件号和卡号
// 缺几项写在标题旁边，没有列出就不写数量。
const left = computed(() => {
  const n = props.rows.reduce((sum, row) => sum + row.missing.length, 0);
  return n > 0 ? $t('osEntry.detail.left', { n }) : undefined;
});
// 没有列出不等于已经交齐，把可能的原因说清楚。
const hint = computed(() => {
  if (props.position === 0) return $t('osEntry.detail.notSent');
  if (props.position === 1)
    return $t(`osEntry.detail.${left.value ? 'unlisted' : 'noneListed'}`);
  const kept = [props.rows, facts.value, retained.value.photos, cleared.value];
  return kept.some((items) => items.length > 0)
    ? ''
    : $t('osEntry.detail.nothingKept');
});

// 一组只有一项时名称已经在标题里，只补原因。
function missingText(row: CheckRow) {
  const single = ['contact', 'files', 'photo', 'registration', 'terms'];
  if (single.includes(row.key)) return row.missing[0]?.reason ?? '';
  return row.missing
    .map((item) => itemText(item))
    .join($t('osEntry.detail.comma'));
}

// 有原因时写在名称后面。
function itemText({ key, reason }: MissingItem) {
  const name = entryLabel(key);
  return reason ? $t('osEntry.detail.reason', { name, reason }) : name;
}

// 交过以后再缺的，或者写了原因的，都是要重新交。
function missingState(row: CheckRow) {
  const again =
    (props.position ?? 0) >= 2 || row.missing.some((item) => item.reason);
  return $t(`osEntry.detail.${again ? 'again' : 'missing'}`);
}
</script>

<template>
  <OsCard :count="left" :title="$t('osEntry.detail.materials')">
    <OsList v-if="rows.length > 0" :label="$t('osEntry.detail.materials')">
      <OsRow v-for="row in rows" :key="row.key">
        {{ $t(`osEntry.detail.${row.key}`) }}
        <template #meta>
          <OsStatus v-if="row.missing.length === 0" kind="good">
            {{ $t('osEntry.detail.given') }}
          </OsStatus>
          <template v-else>
            <OsStatus kind="warn">{{ missingState(row) }}</OsStatus>
            <span v-if="missingText(row)">{{ missingText(row) }}</span>
          </template>
        </template>
      </OsRow>
    </OsList>
    <p v-if="hint" class="entry-materials-hint">{{ hint }}</p>
    <!-- 退回说明按原文列出，不和缺项混在一起。 -->
    <section v-if="notes.length > 0" class="entry-materials-part">
      <h3>{{ label('returnNotes') }}</h3>
      <p v-for="note in notes" :key="note">{{ note }}</p>
    </section>
    <OsFacts v-if="facts.length > 0" class="entry-materials-part" :rows="facts">
      <template v-for="fact in hidden" :key="fact.key" #[fact.key]>
        <EntryMasked
          :case-id="caseId"
          :item="fact.key"
          :label="fact.label"
          :tail="fact.tail"
        />
      </template>
    </OsFacts>
    <div v-if="retained.photos.length > 0" class="entry-materials-photos">
      <PersonnelPhoto
        v-for="{ category, target } in retained.photos"
        :key="`${target.assetId}:${target.edition}`"
        :label="entryLabel(category)"
        :read="() => api.verify.ViewEntryMaterial(target)"
        :shown="
          (readKey: string) =>
            api.verify.AckEntryMaterialView({ ...target, readKey })
        "
      />
    </div>
    <section v-if="cleared.length > 0" class="entry-materials-part">
      <h3>{{ entryLabel('cleared') }}</h3>
      <p v-for="item in cleared" :key="item.field">
        {{ entryLabel(item.field) }} · {{ item.value }}
      </p>
    </section>
  </OsCard>
</template>

<style scoped>
.entry-materials-hint {
  margin: var(--os-s3) 0 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 每一段之间留出距离，不再套卡片。 */
.entry-materials-part {
  margin-top: var(--os-s4);
}

.entry-materials-part h3 {
  margin: 0 0 var(--os-s2);
  font-size: 16px;
  font-weight: var(--os-w-bold);
}

.entry-materials-part p {
  margin: 0;
  overflow-wrap: anywhere;
}

/* 原件按钮放不下就换行 */
.entry-materials-photos {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s3);
  margin-top: var(--os-s4);
}
</style>
