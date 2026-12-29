<script setup lang="ts">
// 图18 左侧八项资料与当场查验，右侧只展示获权证件原件。
import type { Flow } from './workflow';

import { computed, ref } from 'vue';

import { entryLabel, entryValue } from '#/views/app/my-entry/shared/labels';
import { PersonnelPhoto } from '#/views/app/personnel/shared';

import EntryFields from '../entry-fields.vue';
import { acknowledged, identity, photoAccess } from './arrival';
import { field, t } from './display';

const props = defineProps<{ flow: Flow }>();
const { row, view, options, detail, form, api, guard } = props.flow;
const fields = ref<InstanceType<typeof EntryFields>>(); // 现场记录
const person = computed(() => identity(view.value)); // 仅查验需要的项目
const values = computed(() => {
  const data = person.value;
  return {
    name: data.name,
    phone: data.phone,
    kind: entryValue('identity.kind', data.kind),
    number: data.number,
    post: data.post,
    plan: data.day || row.effectiveOn,
    relation: data.relation,
    mode: data.mode ? t(data.mode) : undefined,
  };
});

// 证件回执与当前窗口和版本绑定。
const photos = computed(() => {
  const current = view.value;
  return person.value.photos.map(({ category, assetId, edition }) => {
    const request = { caseId: row.caseId, assetId, edition };
    const source = photoAccess(
      () => options.value.inspect && view.value === current,
      () => api.verify.ViewEntryMaterial(request),
      (readKey) => {
        // 报到已开始时，不给迟到的旧画布签发新回执。
        if (guard.busy.value)
          throw new DOMException('查验已结束', 'AbortError');
        return api.verify.AckEntryMaterialView({ ...request, readKey });
      },
      props.flow.trackPhoto,
    );
    return { assetId, label: entryLabel(category ?? ''), ...source };
  });
});
// 已报到的实际日沿用报到记录，不能改成计划日。
const schema = computed(() => {
  const locked = !!detail.value.actualDay;
  const date = field('day', 'DatePicker', locked || guard.busy.value);
  return locked ? [date] : [date, field('source', 'Input', guard.busy.value)];
});
defineExpose({ validate: () => fields.value?.validate() });
</script>

<template>
  <div class="grid items-start gap-5 md:grid-cols-[minmax(0,1fr)_260px]">
    <section>
      <a-descriptions bordered size="small" :column="2">
        <template v-for="(value, key) in values" :key="key">
          <a-descriptions-item v-if="value" :label="t(key)">
            {{ value }}
          </a-descriptions-item>
        </template>
      </a-descriptions>
      <!-- 查验结果与本人对代录的认可分别记录。 -->
      <a-alert
        v-if="!acknowledged(view)"
        class="mt-4"
        show-icon
        type="warning"
        :message="t(view.confirmation === '本人说有误' ? 'disputed' : 'proxy')"
      />
      <a-alert
        v-if="
          detail.businessDay && values.plan && detail.businessDay < values.plan
        "
        class="mt-4"
        show-icon
        type="info"
        :message="t('early')"
      />
      <template v-if="options.actual">
        <div class="mt-4">
          <EntryFields
            ref="fields"
            :schema="schema"
            :values="{ ...form }"
            @change="Object.assign(form, $event)"
          />
        </div>
        <p v-if="!detail.actualDay" class="text-muted-foreground mb-3">
          {{ t('sourceHelp') }}
        </p>
        <a-checkbox
          v-if="options.confirm"
          v-model:checked="form.matched"
          :disabled="!acknowledged(view) || guard.busy.value"
        >
          {{ t('matched') }}
        </a-checkbox>
      </template>
    </section>
    <!-- 关闭或失权即卸载画布。 -->
    <aside
      v-if="photos.length > 0"
      :inert="guard.busy.value"
      class="grid gap-3"
    >
      <PersonnelPhoto
        v-for="photo in photos"
        :key="photo.assetId"
        inline
        v-bind="photo"
      />
    </aside>
  </div>
</template>
