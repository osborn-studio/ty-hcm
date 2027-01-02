<script setup lang="ts">
// 申请范围来自当前权限，改隶仅修改接收组织并沿用原门店编号。
import type {
  WorkDesk,
  WorkDetail,
  WorkForm,
  WorkItem,
} from '#/api/composables/enterprise-workflow';

import { computed } from 'vue';

import { useI18n } from '@vben/locales';

import { Button } from 'ant-design-vue';

import { OsChange, OsNotice } from '#/components/os';

import { zoneLabel } from '../presentation';
import { messages } from './messages';
import { changeRows } from './presentation';
import { draft, legacyBusiness } from './requests';

const props = defineProps<{
  conflict?: WorkDetail;
  desk: WorkDesk;
  existing: boolean;
}>();
const emit = defineEmits<{ cancel: []; latest: [WorkItem]; save: [] }>();
const form = defineModel<WorkForm>({ required: true });
const { t, locale } = useI18n({ messages, useScope: 'local' });
const org = computed(() => form.value.organization);
const move = computed(() => form.value.business === 'MOVE');
// 时区写名称，不写技术码。
const zoneName = computed(() =>
  zoneLabel(props.desk.zone ?? '', locale?.value ?? 'zh-CN'),
);
const scopes = computed(
  () =>
    props.desk.forms?.filter((choice) => legacyBusiness(choice.business)) ?? [],
);
const index = computed(() =>
  scopes.value.findIndex(
    (c) => c.business === form.value.business && c.id === form.value.objectId,
  ),
);
const scope = computed(() => scopes.value[index.value]);
const files = computed(() =>
  props.desk.evidence?.filter(
    (v) => v.business === form.value.business && v.orgId === scope.value?.orgId,
  ),
);
// 左边是服务器上最新的，右边是这次填的。
const diff = computed(() =>
  changeRows((key) => t(key), props.conflict?.form, form.value),
);
const kinds = computed(() => {
  switch (scope.value?.kind) {
    case 'DEPARTMENT':
    case 'STORE': {
      return ['DEPARTMENT', 'STALL'];
    }
    case 'GROUP': {
      return ['BRAND', 'COMPANY', 'DEPARTMENT', 'STORE'];
    }
    default: {
      return ['COMPANY', 'DEPARTMENT', 'STORE'];
    }
  }
});

// 改变申请对象后撤下上个对象的材料和内容。
function select(event: Event) {
  const item = scopes.value[Number((event.target as HTMLSelectElement).value)];
  if (item && !props.existing) form.value = draft(item);
}
function destination() {
  const target = props.desk.parents?.find(
    (row) => row.orgId === org.value?.parentId,
  );
  if (org.value) org.value.brand = target?.brand ?? '';
}
</script>
<template>
  <form
    class="work-form"
    data-testid="work-editor"
    @submit.prevent="emit('save')"
  >
    <label>
      <span>{{ t('subject') }}</span>
      <select
        data-testid="work-scope"
        :disabled="existing"
        required
        :value="index"
        @change="select"
      >
        <option disabled :value="-1">{{ t('select') }}</option>
        <option v-for="(s, i) in scopes" :key="i" :value="i">
          {{ t(s.business || 'business') }} · {{ s.name }}
        </option>
      </select>
    </label>
    <div v-if="org" class="work-grid">
      <label v-if="move">
        <span>{{ t('parent') }}</span>
        <select
          v-model="org.parentId"
          data-testid="work-parent"
          @change="destination"
        >
          <option v-for="v in desk.parents" :key="v.id" :value="v.orgId">
            {{ v.name }}
          </option>
        </select>
      </label>
      <label v-else>
        <span>{{ t('kind') }}</span>
        <select v-model="org.kind" data-testid="work-kind">
          <option v-for="k in kinds" :key="k" :value="k">{{ t(k) }}</option>
        </select>
      </label>
      <label>
        <span>{{ t('name') }}</span>
        <input
          v-model.trim="org.name"
          data-testid="work-name"
          maxlength="100"
          :readonly="move"
        />
      </label>
      <label>
        <span>{{ t('code') }}</span>
        <input
          v-model.trim="org.code"
          data-testid="work-code"
          maxlength="64"
          :readonly="move"
        />
      </label>
      <label>
        <span>{{ t('brand') }}</span>
        <input
          v-model.trim="org.brand"
          data-testid="work-brand"
          maxlength="64"
          :readonly="move"
        />
      </label>
      <label>
        <span>{{ t('effective') }} · {{ zoneName }}</span>
        <input v-model="org.effectiveOn" data-testid="work-date" type="date" />
      </label>
      <label>
        <span>{{ t('proof') }}</span>
        <select v-model="form.evidenceId" data-testid="work-evidence">
          <option value="">{{ t('noFile') }}</option>
          <option v-for="v in files" :key="v.id" :value="v.id">
            {{ v.name }}
          </option>
        </select>
      </label>
      <label class="work-wide">
        <span>{{ t('reason') }}</span>
        <textarea
          v-model.trim="org.reason"
          data-testid="work-justification"
          maxlength="500"
        ></textarea>
      </label>
    </div>
    <!-- 别人先保存时只能先看差别，不能直接覆盖对方的内容。 -->
    <div v-if="conflict?.item" class="work-part" role="alert">
      <p>
        {{ t('version') }} {{ conflict.item.version }} · {{ t('conflictHint') }}
      </p>
      <OsChange v-if="diff.length > 0" :rows="diff" />
      <OsNotice v-else>{{ t('same') }}</OsNotice>
      <div>
        <Button @click="emit('latest', conflict.item)">
          {{ t('latest') }}
        </Button>
      </div>
    </div>
    <div class="work-buttons">
      <Button
        data-testid="work-save"
        :disabled="!scope || !!conflict"
        html-type="submit"
        type="primary"
      >
        {{ t('SAVE') }}
      </Button>
      <Button @click="emit('cancel')">{{ t('cancel') }}</Button>
    </div>
  </form>
</template>
