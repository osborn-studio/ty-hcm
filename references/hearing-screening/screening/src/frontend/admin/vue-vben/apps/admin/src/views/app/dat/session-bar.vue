<script lang="ts" setup>
import type {
  screeningservicev1_SessionComboBinding as Binding,
  screeningservicev1_SessionInfo as SessionInfo,
} from '#/api';

import { computed, h } from 'vue';

import { LucideRefreshCw } from '@vben/icons';
import { $t } from '@vben/locales';

// 场次选择器 + 绑定信息条（DAT-01 + 支撑能力绑定入口；纯展示组件，状态由父级持有）
const props = defineProps<{
  activityCode: string;
  binding?: Binding;
  sessions: SessionInfo[];
}>();

const emit = defineEmits<{
  // 绑定/换绑入口（父级打开绑定抽屉）
  bind: [];
  // 切换场次
  change: [code: string];
  // 刷新场次清单
  refresh: [];
}>();

// 场次下拉选项：显示名（开始日期 · 人数）；无配置场次显示名=编码原文（服务端已兜底）
const options = computed(() =>
  props.sessions.map((s) => ({
    label: `${s.name}（${s.startDate || '—'} · ${s.subjectCount ?? 0}${$t('page.dat.session.subjectCountUnit')}）`,
    value: s.activityCode ?? '',
  })),
);

// 下拉输入检索（按显示文本模糊匹配）
function filterOption(input: string, option: any) {
  return String(option?.label ?? '')
    .toLowerCase()
    .includes(input.toLowerCase());
}

// 已绑定判定（comboId=0 视为未绑定，契约 §3.1 SessionInfo 口径）
const bound = computed(() => (props.binding?.comboId ?? 0) > 0);
</script>

<template>
  <!-- 外边距交由父级头部行控制，自身仅负责横向排列 -->
  <div class="flex flex-wrap items-center gap-2">
    <!-- 场次选择 -->
    <span class="text-sm">{{ $t('page.dat.session.label') }}</span>
    <a-select
      :filter-option="filterOption"
      :options="options"
      :value="activityCode"
      class="w-80"
      show-search
      @change="(v: any) => emit('change', String(v))"
    />
    <a-tooltip :title="$t('page.dat.session.refresh')">
      <a-button
        :icon="h(LucideRefreshCw)"
        type="link"
        @click="emit('refresh')"
      />
    </a-tooltip>
    <a-divider type="vertical" />
    <!-- 绑定信息条：已绑定显示组合名+条目数，可换绑（二次确认）；未绑定显示引导按钮 -->
    <template v-if="bound">
      <a-tag color="green">
        {{ binding?.comboName }}（{{ binding?.comboItemCount ?? 0
        }}{{ $t('page.dat.binding.itemCountUnit') }}）
      </a-tag>
      <a-popconfirm
        :cancel-text="$t('ui.button.cancel')"
        :ok-text="$t('ui.button.ok')"
        :title="$t('page.dat.binding.rebindConfirm')"
        @confirm="emit('bind')"
      >
        <a-button size="small" type="link">
          {{ $t('page.dat.binding.rebind') }}
        </a-button>
      </a-popconfirm>
    </template>
    <template v-else>
      <a-tag>{{ $t('page.dat.binding.notBound') }}</a-tag>
      <a-button
        size="small"
        type="primary"
        @click="emit('bind')"
      >
        {{ $t('page.dat.binding.bind') }}
      </a-button>
    </template>
  </div>
</template>
