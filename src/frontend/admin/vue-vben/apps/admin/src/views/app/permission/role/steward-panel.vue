<script setup lang="ts">
// 系统管理员角色详情中的指定 HR 负责人区块，候选与公司键均由后端提供。
import type { StewardCandidate } from './steward-session';

import { computed, reactive, ref, watch } from 'vue';

import { $t } from '@vben/locales';
import { useUserStore } from '@vben/stores';

import { notification } from 'ant-design-vue';

import { usePersonnel } from '#/api';

import { stewardCandidates, StewardSession } from './steward-session';

const props = withDefaults(
  defineProps<{
    candidates?: StewardCandidate[]; // 后端筛选的合格候选
    companyKey?: string; // 后端返回的公司稳定键
    companyName?: string; // 公司中文名称
  }>(),
  { candidates: () => [], companyKey: '', companyName: '' },
);
const actor = Number(useUserStore().userInfo?.id ?? 0);
const session = reactive(new StewardSession(usePersonnel().fields, actor));
const attempted = ref(false);
const loading = ref(false);
const candidates = computed(() => stewardCandidates(props.candidates, actor));
const options = computed(() =>
  candidates.value.map((row) => ({
    value: row.id,
    label: [row.realname, row.username].filter(Boolean).join(' · '),
  })),
);
const validation = computed(() => session.validate());
const validationText = computed(() =>
  validation.value ? $t(`personnelFields.stewards.${validation.value}`) : '',
);

// 只有后端返回公司键才读取负责人，缺少候选时不开放指定。
async function load(companyKey: string) {
  if (!companyKey) return;
  loading.value = true;
  try {
    await session.read(companyKey);
  } finally {
    loading.value = false;
  }
}

// 保存前显示具体校验，成功后保留服务端补足提示。
async function save() {
  attempted.value = true;
  if (validation.value || !props.companyKey || candidates.value.length === 0)
    return;
  await session.save(props.companyKey);
  if (!session.issue)
    notification.success({ message: $t('personnelFields.stewards.saved') });
}

// 冲突时最新名单仍使用中文姓名，找不到时不显示成员账号。
function latestNames() {
  return session.assignedIds
    .map((id) => candidates.value.find((row) => row.id === id))
    .map((row) => [row?.realname, row?.username].filter(Boolean).join(' · '))
    .filter(Boolean)
    .join('、');
}

// 公司变化清空旧选择后再读取，不能跨公司沿用版本。
watch(
  () => props.companyKey,
  (companyKey) => {
    session.memberIds = [];
    session.assignedIds = [];
    attempted.value = false;
    void load(companyKey);
  },
  { immediate: true },
);
</script>

<template>
  <section class="mt-5 space-y-3 border-t pt-5" data-testid="steward-panel">
    <h4 class="font-semibold">{{ $t('personnelFields.stewards.title') }}</h4>
    <p class="text-muted-foreground text-sm">
      {{ $t('personnelFields.stewards.hint') }}
    </p>
    <a-alert
      v-if="session.needsBackup"
      type="warning"
      show-icon
      :message="$t('personnelFields.stewards.needsBackup')"
    />
    <a-alert
      v-if="session.issue === 'conflict'"
      type="warning"
      show-icon
      :message="$t('personnelFields.stewards.conflict')"
      :description="`${$t('personnelFields.stewards.latest')}：${latestNames()}`"
    />
    <a-alert
      v-else-if="session.issue === 'unknown'"
      type="warning"
      show-icon
      :message="$t('personnelFields.stewards.unknown')"
    />
    <a-form layout="vertical">
      <a-form-item :label="$t('personnelFields.stewards.company')">
        <a-input :value="companyName" disabled />
      </a-form-item>
      <a-form-item
        :label="$t('personnelFields.stewards.members')"
        :validate-status="attempted && validation ? 'error' : ''"
        :help="attempted ? validationText : ''"
      >
        <a-select
          v-model:value="session.memberIds"
          mode="multiple"
          :options="options"
          :loading="loading || session.busy"
          :placeholder="$t('personnelFields.stewards.candidatePlaceholder')"
          :not-found-content="$t('personnelFields.stewards.empty')"
          option-filter-prop="label"
          data-testid="steward-members"
        />
      </a-form-item>
      <a-form-item
        :label="$t('personnelFields.reason')"
        :validate-status="attempted && !session.reason.trim() ? 'error' : ''"
        :help="
          attempted && !session.reason.trim()
            ? $t('personnelFields.stewards.reason')
            : ''
        "
      >
        <a-textarea
          v-model:value="session.reason"
          :maxlength="500"
          :rows="3"
          data-testid="steward-reason"
        />
      </a-form-item>
      <a-space>
        <a-button
          type="primary"
          :loading="session.busy"
          :disabled="!companyKey || candidates.length === 0"
          data-testid="steward-save"
          @click="save"
        >
          {{ $t('personnelFields.stewards.save') }}
        </a-button>
        <a-button v-if="session.issue" @click="session.read(companyKey)">
          {{ $t('personnelFields.reload') }}
        </a-button>
      </a-space>
    </a-form>
  </section>
</template>
