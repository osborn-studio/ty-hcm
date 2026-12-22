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

import { messages } from './messages';
import { differences, draft, legacyBusiness } from './requests';

const props = defineProps<{
  conflict?: WorkDetail;
  desk: WorkDesk;
  existing: boolean;
}>();
const emit = defineEmits<{ cancel: []; latest: [WorkItem]; save: [] }>();
const form = defineModel<WorkForm>({ required: true });
const { t } = useI18n({ messages, useScope: 'local' });
const org = computed(() => form.value.organization);
const move = computed(() => form.value.business === 'MOVE');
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
const diff = computed(() => differences(props.conflict?.form, form.value));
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
    class="space-y-4"
    data-testid="work-editor"
    @submit.prevent="emit('save')"
  >
    <label>
      <span>
        {{ t('subject') }}
      </span>
      <select
        :value="index"
        :disabled="existing"
        required
        data-testid="work-scope"
        @change="select"
      >
        <option disabled :value="-1">{{ t('select') }}</option>
        <option v-for="(s, i) in scopes" :key="i" :value="i">
          {{ t(s.business || 'business') }} · {{ s.name }}
        </option>
      </select>
    </label>
    <div v-if="org" class="grid grid-cols-1 gap-4 md:grid-cols-3">
      <label v-if="move">
        <span>
          {{ t('parent') }}
        </span>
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
        <span>
          {{ t('kind') }}
        </span>
        <select v-model="org.kind" data-testid="work-kind">
          <option v-for="k in kinds" :key="k" :value="k">{{ t(k) }}</option>
        </select>
      </label>
      <label>
        <span>
          {{ t('name') }}
        </span>
        <input
          v-model.trim="org.name"
          data-testid="work-name"
          maxlength="100"
          :readonly="move"
        />
      </label>
      <label>
        <span>
          {{ t('code') }}
        </span>
        <input
          v-model.trim="org.code"
          data-testid="work-code"
          maxlength="64"
          :readonly="move"
        />
      </label>
      <label>
        <span>
          {{ t('brand') }}
        </span>
        <input
          v-model.trim="org.brand"
          data-testid="work-brand"
          maxlength="64"
          :readonly="move"
        />
      </label>
      <label>
        <span> {{ t('effective') }} · {{ desk.zone }} </span>
        <input v-model="org.effectiveOn" type="date" data-testid="work-date" />
      </label>
      <label>
        <span>
          {{ t('proof') }}
        </span>
        <select v-model="form.evidenceId" data-testid="work-evidence">
          <option value="">{{ t('noFile') }}</option>
          <option v-for="v in files" :key="v.id" :value="v.id">
            {{ v.name }}
          </option>
        </select>
      </label>
      <label class="md:col-span-3">
        <span>
          {{ t('reason') }}
        </span>
        <textarea
          v-model.trim="org.reason"
          maxlength="500"
          data-testid="work-justification"
        ></textarea>
      </label>
    </div>
    <div v-if="conflict?.item" class="space-y-2" role="alert">
      <p>
        {{ t('version') }} {{ conflict.item.version }} · {{ t('before') }} →
        {{ t('after') }}
      </p>
      <p v-for="d in diff" :key="d.key">
        {{ t(d.key) }} · {{ d.before || '—' }} → {{ d.after || '—' }}
      </p>
      <button type="button" @click="emit('latest', conflict.item)">
        {{ t('latest') }}
      </button>
    </div>
    <div class="flex gap-2">
      <button
        class="primary"
        :disabled="!scope || !!conflict"
        data-testid="work-save"
        type="submit"
      >
        {{ t('SAVE') }}
      </button>
      <button type="button" @click="emit('cancel')">{{ t('cancel') }}</button>
    </div>
  </form>
</template>
