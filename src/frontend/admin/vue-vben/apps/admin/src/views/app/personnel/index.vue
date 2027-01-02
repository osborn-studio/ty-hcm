<script setup lang="ts">
// 外层只消费后台授权，不生成静态访问入口。
import {
  computed,
  defineAsyncComponent,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  ref,
  watch,
} from 'vue';
import { useRouter } from 'vue-router';

import { $t } from '@vben/locales';
import { useAccessStore } from '@vben/stores';

import { OsState } from '#/components/os';

import { personnelApi } from '../../../api/personnel';
import { hasRosterRoutes, isDailyMenu, withoutRoster } from './roster-access';
import { forgetRoster, openRosterRow } from './roster-context';
import RosterPanel from './roster-panel.vue';
import { createRoster } from './use-roster';

// 分组菜单只加载日名册，旧入口保留原有的只读返回流程。
const DailyTable = defineAsyncComponent(() => import('./roster-table.vue'));
const access = useAccessStore();
const router = useRouter();
const active = ref(true);

// 沿用选账与后台路由，任一依据失效均不渲染列表。
function visible() {
  return Boolean(
    access.isAccessChecked &&
      access.accessToken &&
      access.accessCodes.includes('hcm:books:enabled') &&
      !access.accessCodes.includes('hcm:books:required') &&
      hasRosterRoutes(access.accessRoutes),
  );
}
const enabled = computed(visible);

// 清场仅影响人员功能，不撤销其他业务。
function revoke() {
  forgetRoster();
  access.setAccessMenus(withoutRoster(access.accessMenus));
  access.setAccessRoutes(withoutRoster(access.accessRoutes));
}

const model = createRoster(personnelApi, visible, revoke);

// 已提交条件与行键必须来自同一页。
function open(key: string, scroll: number) {
  const { query, data, until } = model.state;
  if (
    !query?.snapshot ||
    !visible() ||
    !data?.items?.some((item) => item.key === key)
  )
    return;
  if (until <= Date.now()) {
    model.dispose();
    return;
  }
  openRosterRow(
    { query, key, scroll },
    { until, valid: visible, go: (path) => void router.push(path) },
  );
}

// 已挂载时权限撤回立即移除旧数据。
watch(
  enabled,
  (value) => {
    if (value) return;
    model.dispose();
    forgetRoster();
  },
  { flush: 'sync' },
);

// KeepAlive 不能复用旧名册，恢复时重新从返回上下文加载。
onDeactivated(() => {
  active.value = false;
  model.dispose();
});
onActivated(() => {
  active.value = true;
});
onBeforeUnmount(() => model.dispose());
</script>
<template>
  <DailyTable v-if="active && enabled && isDailyMenu(access.accessRoutes)" />
  <RosterPanel v-else-if="active && enabled" :model="model" @open="open" />
  <OsState v-else kind="denied" role="status" :title="$t('personnel.denied')" />
</template>
