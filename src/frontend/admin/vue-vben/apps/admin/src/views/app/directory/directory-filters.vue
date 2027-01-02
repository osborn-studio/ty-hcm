<script setup lang="ts">
// 清单上面的一条筛选：看哪一天、角色来源和状态、按名称找、重新读取。
import type { Resource } from './model';

import type { OrgTree } from '#/api/composables/enterprise-org';

import { useI18n } from '@vben/locales';

import { Button, Input, Select, Spin } from 'ant-design-vue';

import HistoryToolbar from '../opm/org_unit/history-toolbar.vue';
import { messages } from './locales';
import { useWords } from './words';

defineProps<{
  /** 角色来自企业定义，可按来源和状态筛。 */
  definitions: boolean;
  /** 没有查看权限，不给搜索。 */
  denied: boolean;
  /** 可以按业务日查看的组织。 */
  history?: OrgTree;
  /** 正在读取。 */
  loading: boolean;
  /** 哪一类目录。 */
  resource: Resource;
}>();
const emit = defineEmits<{
  observe: [day: string];
  refresh: [];
  search: [];
}>();
/** 名称、编码或登录名。 */
const keyword = defineModel<string>('keyword', { required: true });
/** 角色来源。 */
const roleKind = defineModel<string>('roleKind', { required: true });
/** 角色状态。 */
const roleState = defineModel<string>('roleState', { required: true });
const { t } = useI18n({ messages, useScope: 'local' });
const w = useWords();

// 第一项是全部，其余按业务含义写。
function choices(all: string, values: string[]) {
  return ['', ...values].map((value) => ({ value, label: t(value || all) }));
}
</script>
<template>
  <div :aria-label="w('filters')" class="directory-filters" role="search">
    <HistoryToolbar
      v-if="history"
      :loading="loading"
      :tree="history"
      @observe="emit('observe', $event)"
    />
    <!-- 来源与业务状态来自同一个角色定义，和 Holo 的启停标志分别处理。 -->
    <!-- 角色页另有来源和状态两个筛选。 -->
    <template v-if="definitions">
      <Select
        v-model:value="roleKind"
        :aria-label="t('origin')"
        class="directory-choice"
        data-testid="role-kind"
        :options="choices('allKinds', ['PRESET', 'CUSTOM'])"
        @change="emit('search')"
      />
      <Select
        v-model:value="roleState"
        :aria-label="t('status')"
        class="directory-choice"
        data-testid="role-state"
        :options="
          choices('allStates', ['DRAFT', 'ENABLED', 'DISABLED', 'ARCHIVED'])
        "
        @change="emit('search')"
      />
    </template>
    <!-- 没有权限时只留刷新，不给搜索。 -->
    <Input
      v-if="!denied"
      v-model:value="keyword"
      allow-clear
      :aria-label="t(resource === 'user' ? 'person' : 'keyword')"
      class="directory-keyword"
      data-testid="keyword"
      :placeholder="t(resource === 'user' ? 'person' : 'keyword')"
      @press-enter="emit('search')"
    />
    <Button v-if="!denied" data-testid="search" @click="emit('search')">
      {{ t('search') }}
    </Button>
    <Button data-testid="refresh" @click="emit('refresh')">
      {{ t('refresh') }}
    </Button>
    <!-- 刷新时旧内容还在，只在这里说明正在读取。 -->
    <span class="directory-reading" role="status">
      <template v-if="loading">
        <Spin size="small" />{{ w('loading') }}
      </template>
    </span>
  </div>
</template>
<style scoped>
.directory-filters {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
  align-items: center;
  margin-bottom: var(--os-s4);
}

.directory-choice {
  width: 144px;

  @media (width <= 760px) {
    flex: 1;
  }
}

/* 手机上搜索框单独占一行，按钮平分下一行。 */
.directory-keyword {
  width: 240px;

  @media (width <= 760px) {
    width: 100%;
  }
}

.directory-filters > :deep(.ant-btn) {
  @media (width <= 760px) {
    flex: 1;
  }
}

/* 读取中不占一整块，免得清单上下跳。 */
.directory-reading {
  display: inline-flex;
  gap: var(--os-s2);
  align-items: center;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);

  @media (width <= 760px) {
    width: 100%;
  }

  &:empty {
    display: none;
  }
}
</style>
