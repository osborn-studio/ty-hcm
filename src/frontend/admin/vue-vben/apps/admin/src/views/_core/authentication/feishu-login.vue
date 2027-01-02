<script setup lang="ts">
// 登录页上的「用飞书登录」。只在后端开启时显示，查询失败时不影响口令登录。
import {
  computed,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  unref,
} from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { $t } from '@vben/locales';

import { Button as AButton } from 'ant-design-vue';

// 判断和流程都在公共模块里，这里只负责显示。
import { readFeishuApp } from '#/api/composables/feishu';
import { dropAttempt } from '#/stores/feishu/attempt';
import { autoHeld, claimAuto, inFeishu } from '#/stores/feishu/auto-login';
import { FEISHU_PATH, offerEntry } from '#/stores/feishu/landing';
import { useFeishuFlow } from '#/stores/feishu/login-flow';
import { returnPage } from '#/stores/feishu/return-page';

import FeishuNotice from './feishu-notice.vue';

const route = useRoute();
const router = useRouter();
const { cancel, notice, phase, startBrowser } = useFeishuFlow();
const enabled = ref(false); // 后端确认开启后才显示
const opening = computed(() => unref(phase) === 'working'); // 正在打开授权页
// 登录后要回到的页面，只接受站内名单。
const target = computed(() => returnPage(route.query.redirect));

/** 转到飞书处理页，用飞书客户端的方式登录。 */
function openClient(auto: boolean) {
  offerEntry({ auto, target: target.value });
  return router.replace(FEISHU_PATH);
}

/** 本人点按钮。在飞书里和在浏览器里走不同的方式。 */
function open() {
  return inFeishu() ? openClient(false) : startBrowser(target.value);
}

/** 读取是否开启。在飞书里登录失效时自动试一次，有说明要看时不试。 */
async function prepare() {
  try {
    enabled.value = Boolean(await readFeishuApp());
  } catch {
    console.warn('[飞书登录] 没有查到是否开启，只提供口令登录');
  }
  if (!enabled.value || !inFeishu() || unref(notice) || autoHeld()) return;
  if (claimAuto()) await openClient(true);
}

/** 从授权页返回时，浏览器会恢复离开前的页面，要停掉「正在打开」。 */
function restore(event: PageTransitionEvent) {
  if (event.persisted) cancel();
}

/** 离开登录页后，上一次的说明不再有用。 */
function forget() {
  notice.value = undefined;
}

// 回到登录页说明上一次没有走完，校验原文不再有用。
onMounted(() => {
  dropAttempt();
  window.addEventListener('pageshow', restore);
  void prepare();
});
// 登录页会被缓存，切走和销毁都要清掉说明。
onDeactivated(forget);
onBeforeUnmount(() => {
  window.removeEventListener('pageshow', restore);
  forget();
});
</script>

<template>
  <div v-if="enabled || notice" class="feishu-login">
    <!-- 关闭时也要能看到上一次失败的原因。 -->
    <FeishuNotice :notice="notice" />
    <AButton v-if="enabled" block :loading="opening" @click="open">
      {{ $t(opening ? 'feishu.opening' : 'feishu.button') }}
    </AButton>
  </div>
</template>

<style scoped>
.feishu-login {
  display: flex;
  flex-direction: column;
  gap: var(--os-s3);
  margin-top: var(--os-s4);
}
</style>
