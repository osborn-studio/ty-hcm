<script setup lang="ts">
// 系统管理员角色详情中的指定 HR 负责人区块，候选与公司键均由后端提供。
import type { StewardCandidate } from './steward-session';

import { computed, onMounted, reactive, ref } from 'vue';

import { $t } from '@vben/locales';
import { useUserStore } from '@vben/stores';

import { notification } from 'ant-design-vue';

import { usePersonnel } from '#/api';
import { OsNotice } from '#/components/os';
import { PersonnelReason } from '#/views/app/personnel/shared';

import StewardHistory from './steward-history.vue';
import { stewardCandidates, StewardSession } from './steward-session';

const actor = Number(useUserStore().userInfo?.id ?? 0);
const session = reactive(new StewardSession(usePersonnel().fields, actor));
const companyKey = ref('');
const attempted = ref(false);
const reasonModal = ref<InstanceType<typeof PersonnelReason>>();
const candidates = computed(() => stewardCandidates(session.candidates, actor));
const people = computed(() => [...session.current, ...candidates.value]);
const options = computed(() =>
  people.value.map((row) => ({
    value: row.memberId,
    label: personLabel(row),
  })),
);
const validation = computed(() => session.validateSelection());
const validationText = computed(() =>
  validation.value ? $t(`personnelFields.stewards.${validation.value}`) : '',
);

// 首次只取可指定公司的目录，默认打开第一家获准公司。
async function loadCatalog() {
  await session.readCatalog();
  const first = session.companies[0]?.companyKey;
  if (first) {
    companyKey.value = first;
    await session.read(first);
  }
}

// 公司切换只使用后端稳定键，旧版本不跨公司沿用。
async function selectCompany(value: string) {
  companyKey.value = value;
  attempted.value = false;
  session.memberIds = [];
  session.assignedIds = [];
  await session.read(value);
}

// 姓名和门店只用于候选展示，不进入账号或日志。
function personLabel(row?: StewardCandidate) {
  return [row?.name, row?.store].filter(Boolean).join(' · ');
}

// 选择合法后使用公共原因弹窗，不在页面跳过原因校验。
function openConfirm() {
  attempted.value = true;
  if (validation.value || !companyKey.value || people.value.length === 0)
    return;
  reasonModal.value?.open();
}

// 保存结果未核实或冲突时抛出，公共弹窗保留刚填写的原因。
async function confirmReason(reason: string) {
  session.reason = reason;
  const failure = await session.save(companyKey.value);
  if (session.issue) throw failure;
  notification.success({ message: $t('personnelFields.stewards.saved') });
}

// 冲突时的最新名单使用后端姓名与门店。
function peopleNames(rows?: StewardCandidate[]) {
  return (rows ?? [])
    .map((row) => personLabel(row))
    .filter(Boolean)
    .join('、');
}

onMounted(loadCatalog);
</script>

<template>
  <section class="space-y-3" data-testid="steward-panel">
    <h3>{{ $t('personnelFields.stewards.title') }}</h3>
    <p class="access-hint">{{ $t('personnelFields.stewards.hint') }}</p>
    <OsNotice v-if="session.needsBackup" kind="warn">
      {{ $t('personnelFields.stewards.needsBackup') }}
    </OsNotice>
    <!-- 两人同时修改时写出最新名单，方便对照后重填。 -->
    <OsNotice v-if="session.issue === 'conflict'" kind="bad">
      <strong>{{ $t('personnelFields.stewards.conflict') }}</strong>
      <p>
        {{ $t('personnelFields.stewards.latest') }} ·
        {{ peopleNames(session.current) || $t('os.none') }}
      </p>
    </OsNotice>
    <OsNotice v-else-if="session.issue === 'unknown'" kind="warn">
      {{ $t('personnelFields.stewards.unknown') }}
    </OsNotice>
    <OsNotice
      v-else-if="session.issue === 'rejected' && session.saveMessage"
      kind="bad"
    >
      {{ session.saveMessage }}
    </OsNotice>
    <a-form layout="vertical">
      <a-form-item :label="$t('personnelFields.stewards.company')">
        <a-select
          :value="companyKey || undefined"
          :options="
            session.companies.map((row) => ({
              value: row.companyKey,
              label: row.name,
            }))
          "
          :loading="session.busy"
          :placeholder="$t('personnelFields.select')"
          @change="selectCompany"
        />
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
          :loading="session.busy"
          :placeholder="$t('personnelFields.stewards.candidatePlaceholder')"
          :not-found-content="$t('personnelFields.stewards.empty')"
          option-filter-prop="label"
          data-testid="steward-members"
        />
      </a-form-item>
      <a-space>
        <a-button
          :loading="session.busy"
          :disabled="!companyKey || people.length === 0"
          data-testid="steward-save"
          @click="openConfirm"
        >
          {{ $t('personnelFields.stewards.save') }}
        </a-button>
        <a-button v-if="session.issue" @click="session.read(companyKey)">
          {{ $t('personnelFields.reload') }}
        </a-button>
      </a-space>
    </a-form>
    <div v-if="session.history.length > 0" class="access-block">
      <h3>{{ $t('personnelFields.stewards.history') }}</h3>
      <StewardHistory :rows="session.history" />
    </div>
    <PersonnelReason
      ref="reasonModal"
      :title="$t('personnelFields.stewards.save')"
      :label="$t('personnelFields.stewards.reason')"
      :consequence="$t('personnelFields.stewards.hint')"
      :save="confirmReason"
    />
  </section>
</template>
<style scoped src="../../access/access.css"></style>
<style scoped src="./role.css"></style>
