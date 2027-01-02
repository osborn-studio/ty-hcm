<script setup lang="ts">
// 图21只读原档，先给原来的工作要点。原岗位不设为新任职的默认值。
import type { Former } from './binding';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { entryValue } from '#/views/app/my-entry/shared/labels';

import OsCard from '../../../../components/os/os-card.vue';
import OsNotice from '../../../../components/os/os-notice.vue';
import { t } from '../intake/labels';
import WideFacts from '../proxy/wide-facts.vue';

const props = defineProps<{ former: Former }>();

// 证件类型按名称显示，其余照原文。
function factRows(values: Record<string, string>) {
  return Object.entries(values).map(([key, value]) => ({
    key,
    label: t(key),
    value: key === 'identityType' ? entryValue('identity.kind', value) : value,
  }));
}
const history = computed(() => factRows(props.former.history));
const profile = computed(() => factRows(props.former.profile));
// 姓名没有权限看时只说后半句。
const prior = computed(() =>
  [props.former.profile.name, t('prior')].filter(Boolean).join(' '),
);
</script>
<template>
  <OsCard v-if="history.length > 0" class="former-card" :title="t('history')">
    <p class="former-note">{{ t('reference') }}</p>
    <WideFacts :rows="history" />
    <p class="former-note">{{ t('numberHint') }}</p>
    <p v-if="former.history.lastDay" class="former-day">
      {{ t('after', { day: former.history.lastDay }) }}
    </p>
  </OsCard>
  <OsCard
    v-if="profile.length > 0 || former.reenter.length > 0"
    class="former-card"
    :title="t('profile')"
  >
    <WideFacts v-if="profile.length > 0" :rows="profile" />
    <!-- 失效的证件和银行卡不带过来，逐条写明要重新交。 -->
    <OsNotice v-for="key in former.reenter" :key="key" class="former-again">
      {{ t(key) }}
    </OsNotice>
  </OsCard>
  <!-- 看完原来的工作再说这次谁办什么 -->
  <OsNotice class="former-card">
    <strong>{{ $t('osEntry.rehire.next') }}</strong>
    <ul class="former-next">
      <li>{{ prior }}</li>
      <li>{{ t('otherJob') }}</li>
      <li>{{ t('account') }}</li>
    </ul>
  </OsNotice>
</template>
<style scoped>
/* 抽屉默认行距太紧，资料和说明都放宽到正文行距 */
.former-card {
  line-height: var(--os-lh);
}

/* 说明和资料之间留一点空 */
.former-note,
.former-day {
  margin: var(--os-s1) 0;
}

.former-note {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 最早能填哪天直接影响下面的入职日期，写重一些。 */
.former-day {
  margin-top: var(--os-s2);
  font-weight: var(--os-w-medium);
}

.former-again {
  margin-top: var(--os-s2);
}

/* 要办的事逐条列出 */
.former-next {
  padding-left: 1.2em;
  margin: var(--os-s1) 0 0;
  list-style: disc;
}
</style>
