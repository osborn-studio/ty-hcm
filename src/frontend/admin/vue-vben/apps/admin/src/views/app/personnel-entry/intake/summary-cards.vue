<script setup lang="ts">
// 只按实际人数汇总，启用名单同人多行按一人计。
import { $t } from '@vben/locales';

import OsStatus from '../../../../components/os/os-status.vue';
import { t } from './labels';

const props = defineProps<{
  eligible: number;
  invalid: number;
  opening?: boolean; // 录入在职员工时换一套说法
  total: number;
}>();

// 新员工直接说「不能导入」，在职名单仍说「有问题」。
function caption(key: string) {
  if (key === 'eligible' && props.opening) return t('canOpen');
  if (key === 'invalid' && !props.opening) return $t('osEntry.intake.blocked');
  return t(key);
}
// 有人时才用图形标出正常和出错，没有人只写数字。
const kinds = { total: undefined, eligible: 'good', invalid: 'bad' } as const;
</script>
<template>
  <ul class="summary-cards">
    <!-- 数字最大，名称在上，出错的带图形 -->
    <li v-for="(count, key) in { total, eligible, invalid }" :key="key">
      <OsStatus v-if="kinds[key] && count > 0" :kind="kinds[key]">
        {{ caption(key) }}
      </OsStatus>
      <span v-else class="summary-cards-name">{{ caption(key) }}</span>
      <strong>{{ t('people', { n: count }) }}</strong>
    </li>
  </ul>
</template>
<style scoped>
/* 三个数字始终并排，手机上收窄间距 */
.summary-cards {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--os-s3);
  padding: 0;
  margin: 0;
  list-style: none;

  @media (width <= 760px) {
    gap: var(--os-s2);
  }
}

.summary-cards li {
  min-width: 0;
  padding: var(--os-s3) var(--os-s4);
  background: var(--os-sunken);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-md);

  @media (width <= 760px) {
    padding: var(--os-s2) var(--os-s3);
  }
}

/* 没有图形的名称用次要颜色 */
.summary-cards-name {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.summary-cards strong {
  display: block;
  font-size: var(--os-t-xl);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
}
</style>
