<script setup lang="ts">
// 原件由公用查看器临时绘制，切换任职时连同画布一起卸载。
import type { photoRequests } from './model';

import { $t } from '@vben/locales';

import { usePersonnel } from '#/api';

import { PersonnelPhoto } from '../shared';

const props = defineProps<{
  photos: ReturnType<typeof photoRequests>; // 原件授权和对应的名册定位
}>();
const { verify } = usePersonnel();
const t = (key: string) => $t(`personnelDetail.${key}`); // 照片标题

// 同类原件共用标题，不预读照片内容。
function group(bank: boolean) {
  return props.photos.filter(
    (photo) => (photo.category === 'BANK_CARD') === bank,
  );
}
</script>

<template>
  <template v-for="bank in [true, false]" :key="String(bank)">
    <div
      v-if="group(bank).length > 0"
      class="border-border grid grid-cols-[36%_1fr] border-b border-r"
    >
      <dt class="bg-muted text-muted-foreground px-3 py-2">
        {{ t(bank ? 'bankPhoto' : 'identityPhoto') }}
      </dt>
      <dd class="m-0 flex flex-wrap items-center px-3">
        <PersonnelPhoto
          v-for="{ category, input } in group(bank)"
          :key="input.assetId"
          :label="t(category)"
          :read="() => verify.ViewEntryMaterial(input)"
          :shown="
            (readKey: string) =>
              verify.AckEntryMaterialView({ ...input, readKey })
          "
        />
      </dd>
    </div>
  </template>
</template>
