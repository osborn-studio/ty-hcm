<script setup lang="ts">
// 图18 左侧八项资料与当场查验，右侧只展示获权证件原件。
import type { Flow } from './workflow';

import { computed, ref } from 'vue';

import { $t } from '@vben/locales';

import { entryLabel, entryValue } from '#/views/app/my-entry/shared/labels';
import { PersonnelPhoto } from '#/views/app/personnel/shared';

import OsNotice from '../../../../components/os/os-notice.vue';
import EntryFields from '../entry-fields.vue';
import FactGrid from '../verify/fact-grid.vue';
import { acknowledged, identity, photoAccess } from './arrival';
import { field, t } from './display';

const props = defineProps<{ flow: Flow }>();
const { row, view, options, detail, form, api, guard } = props.flow;
const fields = ref<InstanceType<typeof EntryFields>>(); // 现场记录
const person = computed(() => identity(view.value)); // 仅查验需要的项目
const plan = computed(() => person.value.day || row.effectiveOn); // 批准的日期
const facts = computed(() => {
  const data = person.value;
  const values = {
    name: data.name,
    phone: data.phone,
    kind: entryValue('identity.kind', data.kind),
    number: data.number,
    post: data.post,
    plan: plan.value,
    relation: data.relation,
    mode: data.mode ? t(data.mode) : undefined,
  };
  // 后端没给的项目不显示，不留空行。
  return Object.entries(values).flatMap(([key, value]) =>
    value ? [{ key, label: t(key), value }] : [],
  );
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
// 不能按实改期的人也能打开查验，不叫他去做办不了的事。
const early = computed(() => (options.value.confirm ? 'early' : 'earlyOther'));
// 可以确认但还没勾选时，说明为什么主按钮不能点。
const untick = computed(
  () => options.value.confirm && acknowledged(view.value) && !form.matched,
);
defineExpose({ validate: () => fields.value?.validate() });
</script>

<template>
  <div class="check" :class="{ 'check-wide': photos.length > 0 }">
    <FactGrid class="check-facts" :rows="facts" />
    <!-- 关闭或失权即卸载画布。 -->
    <aside
      v-if="photos.length > 0"
      :inert="guard.busy.value"
      class="check-photos"
    >
      <PersonnelPhoto
        v-for="photo in photos"
        :key="photo.assetId"
        inline
        v-bind="photo"
      />
    </aside>
    <div class="check-form">
      <!-- 查验结果与本人对代录的认可分别记录。 -->
      <OsNotice v-if="!acknowledged(view)" kind="warn">
        {{ t(view.confirmation === '本人说有误' ? 'disputed' : 'proxy') }}
      </OsNotice>
      <OsNotice v-if="detail.businessDay && plan && detail.businessDay < plan">
        {{ t(early) }}
      </OsNotice>
      <template v-if="options.actual">
        <EntryFields
          ref="fields"
          single-column
          :schema="schema"
          :values="{ ...form }"
          @change="Object.assign(form, $event)"
        />
        <p v-if="!detail.actualDay" class="check-help">{{ t('sourceHelp') }}</p>
        <a-checkbox
          v-if="options.confirm"
          v-model:checked="form.matched"
          class="check-matched"
          :disabled="!acknowledged(view) || guard.busy.value"
        >
          {{ t('matched') }}
        </a-checkbox>
        <p v-if="untick" class="check-help">
          {{ $t('osEntry.arrival.tick') }}
        </p>
      </template>
    </div>
  </div>
</template>

<style scoped>
.check {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s4);
  align-items: start;
}

/* 宽屏照片放右侧，和左边的资料对着看。手机上照片排在勾选之前。 */
.check-wide {
  @media (width > 760px) {
    grid-template-rows: auto 1fr;
    grid-template-columns: minmax(0, 1fr) 260px;
  }
}

.check-facts {
  padding: var(--os-s2) var(--os-s4);
  border: var(--os-bw) solid var(--os-line);
  border-radius: var(--os-r-lg);
}

.check-photos {
  display: grid;
  gap: var(--os-s3);

  @media (width > 760px) {
    grid-row: 1 / span 2;
    grid-column: 2;
  }
}

.check-form {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--os-s2);
}

.check-help {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 勾选是确认到岗的前提，单独框出来，整块都能点。 */
.check-matched {
  align-items: center;
  min-height: var(--os-ctl);
  padding: var(--os-s2) var(--os-s3);
  border: var(--os-bw) solid var(--os-line-control);
  border-radius: var(--os-r-md);
}
</style>
