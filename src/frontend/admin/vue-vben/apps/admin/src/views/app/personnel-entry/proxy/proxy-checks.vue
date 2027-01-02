<script setup lang="ts">
// 请本人逐项核对，没有一次全选。需要说明时写在同一处。
import { computed } from 'vue';

import OsCard from '../../../../components/os/os-card.vue';
import OsIcon from '../../../../components/os/os-icon.vue';
import { label } from '../presentation';
import { itemLabel } from './missing';

const props = defineProps<{
  checked: string[]; // 已经核对的项目
  explain?: 'correctionReason' | 'loginReason'; // 要写哪一种说明
  items: string[]; // 需要本人核对的项目
  meeting: boolean; // 当面核对
}>();
defineEmits<{ toggle: [key: string] }>();
const explanation = defineModel<string>({ default: '' }); // 说明原文
const done = computed(
  () => props.items.filter((key) => props.checked.includes(key)).length,
);
</script>

<template>
  <OsCard
    :count="items.length > 0 ? `${done}/${items.length}` : undefined"
    :title="
      label(items.length > 0 ? 'checkedItems' : (explain ?? 'checkedItems'))
    "
  >
    <p v-if="meeting" class="proxy-checks-note">{{ label('openPhotos') }}</p>
    <!-- 每一项单独按下，再按一次取消。 -->
    <ul v-if="items.length > 0" class="proxy-checks-list">
      <li v-for="key in items" :key="key">
        <button
          :aria-pressed="checked.includes(key)"
          :data-check="key"
          type="button"
          @click="$emit('toggle', key)"
        >
          <!-- 方框和文字一起表示有没有核对过 -->
          <i class="proxy-checks-box">
            <OsIcon v-if="checked.includes(key)" name="done" small />
          </i>
          <span>
            {{ itemLabel(key) }} ·
            {{ label(checked.includes(key) ? 'checked' : 'confirmChecked') }}
          </span>
        </button>
      </li>
    </ul>
    <!-- 说明和核对放在一起，写完再提交 -->
    <label v-if="explain" class="proxy-checks-explain" data-entry="reason">
      <span>{{ label(explain) }}</span>
      <a-textarea v-model:value="explanation" :maxlength="500" :rows="2" />
    </label>
  </OsCard>
</template>

<style scoped>
/* 先看原件的提醒 */
.proxy-checks-note {
  margin: 0 0 var(--os-s2);
  color: var(--os-ink-2);
}

/* 电脑上一行排几项，手机上一行一项 */
.proxy-checks-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 280px), 1fr));
  gap: var(--os-s2);
  padding: 0;
  margin: 0;
  list-style: none;
}

/* 整行都能按 */
.proxy-checks-list button {
  display: flex;
  gap: var(--os-s2);
  align-items: center;
  width: 100%;
  min-height: var(--os-ctl);
  padding: var(--os-s2) var(--os-s3);
  text-align: left;
  cursor: pointer;
  background: var(--os-surface);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}

/* 空方框表示还没核对，核对后打勾。 */
.proxy-checks-box {
  display: grid;
  flex: none;
  place-items: center;
  width: 20px;
  height: 20px;
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-sm);
}

/* 按下的是选中状态，用底色和对勾一起表示。 */
.proxy-checks-list button[aria-pressed='true'] {
  background: var(--os-selected);
  border-color: var(--os-action);
}

/* 说明在清单下面单独一块 */
.proxy-checks-explain {
  display: block;
  margin-top: var(--os-s4);
}

.proxy-checks-explain span {
  display: block;
  margin-bottom: var(--os-s1);
  font-weight: var(--os-w-medium);
}
</style>
