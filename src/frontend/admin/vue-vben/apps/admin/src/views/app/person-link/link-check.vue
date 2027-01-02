<script setup lang="ts">
// 提交前的核对：给哪个账号、对上谁、通过后会怎样。现在什么都不变。
import type { LinkDraft } from './link-draft';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { OsFacts, OsNotice } from '#/components/os';

import { accountText, placeText, reasonText } from './form';
import { messages } from './messages';

const props = defineProps<{ draft: LinkDraft }>();
const { t } = useI18n({ messages, useScope: 'local' });

// 名字不一样可能是选错了人。看不到账号显示名时也提醒。
const differs = computed(
  () => props.draft.picked?.name !== props.draft.account?.name,
);
// 员工的姓名、工号、门店和岗位分开列，方便逐项核对。
const facts = computed(() => {
  const { account, picked, reason, source } = props.draft;
  const no = picked?.staffNo && t('staffNo', { no: picked.staffNo });
  return [
    {
      key: 'who',
      label: t('who'),
      value: accountText(account?.name, account?.username),
    },
    // 接口只给有没有对应，不给现在是谁。
    {
      key: 'now',
      label: t('now'),
      value: t(account?.bound ? 'somebody' : 'nobody'),
    },
    {
      key: 'employee',
      label: t('employee'),
      value: [picked?.name, no, placeText(picked)].filter(Boolean).join(' · '),
    },
    {
      key: 'source',
      label: t('source'),
      value: t(source === 'LIST' ? 'list' : 'roster'),
    },
    { key: 'reason', label: t('reasonLabel'), value: reasonText(reason) },
  ];
});

// 分工的数量这里就知道，单独授予的权限和委托提交后才有准确数量。
const after = computed(() => {
  const grants = props.draft.account?.grants ?? 0;
  return [
    t('afterEnd'),
    grants > 0 ? t('afterRevoke', { grants }) : t('afterKeep'),
    t('afterCount'),
  ];
});
</script>
<template>
  <section class="access-block check" data-testid="link-check">
    <h3>{{ t('check') }}</h3>
    <!-- 先写明现在什么都不变，再列核对内容。 -->
    <OsNotice>{{ t('checkNote') }}</OsNotice>
    <div class="access-box"><OsFacts :rows="facts" /></div>
    <OsNotice v-if="differs" kind="warn">{{ t('differs') }}</OsNotice>
    <!-- 通过后的影响，换人和首次对应都会发生。 -->
    <div class="access-box">
      <h4>{{ t('after') }}</h4>
      <ul>
        <li v-for="line in after" :key="line">{{ line }}</li>
      </ul>
    </div>
  </section>
</template>
<style scoped src="../access/access.css"></style>
<style scoped>
.check {
  display: grid;
  gap: var(--os-s3);
}

.check > h3 {
  margin: 0;
}

/* 影响逐条列出，字号和核对内容一致。 */
.check h4 {
  margin: 0 0 var(--os-s1);
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-bold);
}

.check ul {
  display: grid;
  gap: var(--os-s1);
  padding-left: 1.2em;
  margin: 0;
  font-size: var(--os-t-sm);
  list-style: disc;
}
</style>
