<script setup lang="ts">
// 只有改期核验权的 HR 也能查看预览给出的有效期所在原件。
import type { Change } from './change';

import { computed } from 'vue';

import { $t } from '@vben/locales';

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
  <section v-if="photos.length > 0" class="expiry">
    <p>{{ $t('osEntry.arrival.expiryHow') }}</p>
    <div class="expiry-buttons">
      <PersonnelPhoto
        v-for="file in photos"
        :key="file.assetId"
        v-bind="file"
      />
    </div>
    <EntryFields
      single-column
      :schema="schema"
      :values="{ ...form }"
      @change="Object.assign(form, $event)"
    />
    <!-- 没看过原件或没写情况时不能下结论。 -->
    <div class="expiry-buttons">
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

<style scoped>
.expiry {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s2);
  padding: var(--os-s3);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-md);
}

.expiry p {
  margin: 0;
}

.expiry-buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.expiry-buttons > * {
  @media (width <= 760px) {
    min-height: var(--os-ctl);
  }
}
</style>
