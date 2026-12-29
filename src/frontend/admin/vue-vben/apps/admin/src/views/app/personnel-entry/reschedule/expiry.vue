<script setup lang="ts">
// 只有改期核验权的 HR 也能查看预览给出的有效期所在原件。
import type { Change } from './change';

import { computed } from 'vue';

import { entryLabel } from '#/views/app/my-entry/shared/labels';
import { PersonnelPhoto } from '#/views/app/personnel/shared';

import { identity, photoAccess } from '../arrival/arrival';
import { field, t } from '../arrival/display';
import EntryFields from '../entry-fields.vue';

const props = defineProps<{ model: Change }>();
const { proposal, row, shown, check, api, form, guard } = props.model;
const schema = [field('explanation', 'Textarea')]; // 复核情况
// 每次重新预览都必须在对应新日期下展示并回执。
const photos = computed(() => {
  const preview = proposal.value;
  const files = identity({ originals: preview?.originals }).photos;
  const seen = new Set<string>();
  return files.map(({ category, assetId, edition }) => {
    const request = { caseId: row.caseId, assetId, edition };
    const access = photoAccess(
      () => preview === proposal.value && check.value,
      () => api.verify.ViewEntryMaterial(request),
      async (readKey) => {
        await api.verify.AckEntryMaterialView({ ...request, readKey });
        if (preview !== proposal.value || !check.value) return;
        seen.add(String(assetId));
        shown.value = seen.size === files.length;
      },
    );
    return { assetId, label: entryLabel(category ?? ''), ...access };
  });
});
</script>

<template>
  <section v-if="photos.length > 0" class="my-4 grid gap-3">
    <PersonnelPhoto v-for="file in photos" :key="file.assetId" v-bind="file" />
    <EntryFields
      :schema="schema"
      :values="{ ...form }"
      @change="Object.assign(form, $event)"
    />
    <div class="flex gap-3">
      <a-button
        v-for="choice in ['CURRENT', 'EXPIRED'] as const"
        :key="choice"
        :disabled="guard.busy.value || !shown || !form.explanation.trim()"
        @click="model.recheck(choice)"
      >
        {{ t(choice) }}
      </a-button>
    </div>
  </section>
</template>
