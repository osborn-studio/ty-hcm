<script setup lang="ts">
import type { PhotoSource } from '../personnel/shared/photo-viewer';
import type { EntryItem } from './home';
import type { EntryData } from './shared/fields';

// 填写前的首页：还要交的、已经交的、选交的各一组，照片可以直接在这里传。
import type { MaterialPart } from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { OsCard, OsList, OsNotice, OsStatus } from '#/components/os';
import { PersonnelPhoto } from '#/views/app/personnel/shared';

import EntryFixed from './entry-fixed.vue';
import EntryProgress from './entry-progress.vue';
import { entryItems, entryTally } from './home';
import { entryLabel, materialName } from './shared';
import EntryBoth from './shared/entry-both.vue';
import EntryRow from './shared/entry-row.vue';
import EntryUpload from './shared/entry-upload.vue';
import { uploadCaption, useSending } from './shared/uploading';
import { text } from './words';

const props = defineProps<{
  data: EntryData; // 当前单据的可见内容
  disabled: boolean; // 正在办理其他事
  kindSaved: boolean; // 证件类型已经定下
  send: (category: string, part: MaterialPart) => Promise<unknown>; // 上传
  sources?: Record<string, PhotoSource>; // 查看原件
  version?: string; // 单据版本
}>();
defineEmits<{ both: [checked: boolean]; open: [step: number] }>();
const items = computed(() => entryItems(props.data));
const tally = computed(() => entryTally(items.value));
const { locked, track } = useSending();
// 三组各有标题，空的那一组不出现。
const groups = computed(() =>
  [
    { key: 'todo', rows: items.value.filter((i) => i.required && !i.done) },
    { key: 'done', rows: items.value.filter((i) => i.done) },
    {
      key: 'optional',
      rows: items.value.filter((i) => !i.required && !i.done),
    },
  ].filter((group) => group.rows.length > 0),
);
const first = computed(() => items.value.find((i) => i.required && !i.done));

// 本人资料只能看，说明沿用的是在用资料，写清这张单只差哪几张照片。
const kept = computed(() => {
  const profile = items.value.find((item) => item.key === 'profile');
  if (!profile || profile.editable) return '';
  const names = items.value
    .filter((item) => item.required && !item.done)
    .map((item) => entryLabel(item.key));
  if (names.length === 0) return text('keptReady');
  return text('keptLacking', { names: names.join($t('myEntry.separator')) });
});

// 证件类型决定拍哪几张，没定下之前不让拍。
function waiting(item: EntryItem) {
  return item.key.startsWith('ID_') && !props.kindSaved;
}

// 现在能在首页直接传的照片。
function uploads(item: EntryItem) {
  return item.editable && !waiting(item);
}

// 本人资料的按钮：没填完去填写，填完能改，不能改的只核对。
function action(item: EntryItem) {
  if (!item.editable) return entryLabel('recheck');
  return entryLabel(item.done ? 'edit' : 'startFill');
}

// 每一项的名字，本人资料和银行卡在同一页填。
function title(item: EntryItem) {
  return entryLabel(item.key === 'profile' ? 'personalBank' : item.key);
}

// 第二行说明还差什么，或者照片怎么拍。
function note(item: EntryItem) {
  if (item.done) return '';
  if (item.key !== 'profile')
    return waiting(item) ? text('kindFirst') : entryLabel(item.key, 'Note');
  const names = item.lacking.map((key) => entryLabel(key));
  return text('lacking', { names: names.join($t('myEntry.separator')) });
}
</script>

<template>
  <EntryProgress :done="tally.done" :total="tally.total" />
  <OsNotice v-if="kept">{{ kept }}</OsNotice>
  <EntryFixed :data="data" />
  <OsCard
    v-for="group in groups"
    :key="group.key"
    :count="group.rows.length"
    :title="text(group.key)"
  >
    <p v-if="group.key === 'optional'" class="entry-home-note">
      {{ text('optionalNote') }}
    </p>
    <OsList :label="text(group.key)">
      <EntryRow v-for="item in group.rows" :key="item.key" :name="item.key">
        {{ title(item) }}
        <!-- 第二行写情况，交过的可以打开看。 -->
        <template #meta>
          <OsStatus v-if="item.done" kind="good">
            {{ text(item.key === 'profile' ? 'filled' : 'handed') }}
          </OsStatus>
          <PersonnelPhoto
            v-if="item.done && sources?.[item.key]"
            v-bind="sources[item.key]!"
            :label="materialName(entryLabel(item.key), 1)"
          />
          <span v-if="note(item)">{{ note(item) }}</span>
        </template>
        <!-- 右边只放一个动作。第一项没交的用主按钮。 -->
        <template v-if="item.key === 'profile' || uploads(item)" #action>
          <a-button
            v-if="item.key === 'profile'"
            :type="item === first ? 'primary' : 'default'"
            @click="$emit('open', 1)"
          >
            {{ action(item) }}
          </a-button>
          <EntryUpload
            v-else
            :category="item.key"
            :disabled="disabled || locked(item.key)"
            :label="uploadCaption(item.done, item.required)"
            :present="item.done"
            :primary="item === first"
            :send="send"
            :version="version"
            @busy="track(item.key, $event)"
          />
        </template>
      </EntryRow>
    </OsList>
    <EntryBoth
      v-if="
        group.rows.some((item) => item.key.startsWith('ID_') && uploads(item))
      "
      :data="data"
      @both="$emit('both', $event)"
    />
  </OsCard>
  <div class="entry-home-note">
    <p>{{ $t('myEntry.format') }}</p>
    <p>{{ text('eachSaved') }}</p>
  </div>
</template>

<style scoped>
.entry-home-note {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.entry-home-note p {
  margin: 0;
}
</style>
