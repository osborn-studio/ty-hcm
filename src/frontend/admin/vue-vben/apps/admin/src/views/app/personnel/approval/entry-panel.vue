<script setup lang="ts">
// 入职审批按当前待办读取独立核验资料和已获准原件。
import type { Comparison } from './comparison';
import type { Entry, Ticket } from './desk';

import { computed, onMounted, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import { personnelMessage, usePersonnel } from '#/api';

import OsCard from '../../../../components/os/os-card.vue';
import {
  PersonnelHistory,
  PersonnelPhoto,
  PersonnelState,
  PersonnelSteps,
} from '../shared';
import Block from './block.vue';
import { currentTicket } from './comparison';
import { deskTime, entryPhotos, target } from './desk';
import Fields from './fields.vue';
import { t } from './labels';
import {
  entryAccess,
  entryOffer,
  entryPerson,
  entryResults,
  entrySeat,
  entryWork,
} from './points';
import ReviewChecks from './review-checks.vue';
import Revised from './revised.vue';

const props = defineProps<{ row: Ticket; zone?: string }>();
const emit = defineEmits<{
  ready: [value: boolean];
  ticket: [value: Ticket];
}>();
const api = usePersonnel();
const entry = shallowRef<Entry>(); // 审批投影
const detail = shallowRef<Comparison>({}); // 当代核对结论
const error = shallowRef(''); // 不回显请求
const photos = shallowRef<ReturnType<typeof entryPhotos>>(); // 本次查看回执
// 门店和工资没有权限时要写明，不能当作没填。
const access = computed(() => entryAccess(entry.value ?? {}, props.row));

// 将每份照片与原申请绑定。
function prepare(data: Entry, caseId?: string) {
  return entryPhotos(data.originals ?? [], (ref) =>
    api.verify.AckApprovalOriginal({ ...ref, caseId }),
  );
}

// 每次重读清空旧回执，不能跨单沿用。
async function load() {
  emit('ready', false);
  entry.value = undefined;
  photos.value = undefined;
  error.value = '';
  try {
    const caseId = props.row.caseId;
    const [data, reply] = await Promise.all([
      api.verify.ReadEntryVerification({ caseId, purpose: 'APPROVAL' }),
      api.approval.ReadPersonnelPageCompare(target(props.row)),
    ]);
    detail.value = reply.comparison ?? {};
    emit('ticket', currentTicket(props.row, detail.value));
    photos.value = prepare(data, caseId);
    entry.value = data;
  } catch (error_) {
    error.value = personnelMessage(error_, 'failed');
  }
}
onMounted(load);

// 只在画布已展示且服务器接受后同步按钮。
async function shown(
  file: ReturnType<typeof entryPhotos>['files'][number],
  key: string,
) {
  const current = photos.value;
  await file.shown(key);
  if (current === photos.value) emit('ready', Boolean(current?.ready()));
}
</script>

<template>
  <PersonnelState
    :state="entry ? 'ready' : error ? 'failed' : 'loading'"
    :message="error"
    @retry="load"
  >
    <template v-if="entry">
      <PersonnelSteps
        :steps="['verify', 'approve', 'arrive'].map(t)"
        :current="1"
      />
      <!-- 先看上次退回后改了什么，再看这次的要点。 -->
      <Revised :detail="detail" />
      <OsCard :title="$t('osEntry.approval.points')">
        <div class="desk-points">
          <p v-if="entry.employeeName" class="desk-points-name">
            {{ entry.employeeName }}
          </p>
          <Fields
            title="arrangement"
            :always="access.always"
            :denied="access.denied"
            :values="entryOffer(entry, row)"
          />
          <Fields title="check" :values="entryResults(entry, detail)" />
        </div>
      </OsCard>
      <!-- 要点没有列过的安排，同一项不重复。 -->
      <Fields
        :heading="$t('osEntry.approval.more')"
        :values="entryWork(entry)"
      />
      <Fields title="headcount" :values="entrySeat(entry, detail)" />
      <ReviewChecks :detail="detail" entry />
      <Fields title="identity" :values="entryPerson(entry)" />
      <!-- 身份证件独立绘制，登记表和其他材料不显示原件入口。 -->
      <Block v-if="photos?.files.length" :title="t('photos')" layout="grid">
        <PersonnelPhoto
          v-for="file in photos.files"
          :key="file.ref.assetId"
          inline
          :label="t(file.category ?? 'ID_INFO')"
          :read="
            () =>
              api.verify.ViewApprovalOriginal({
                ...file.ref,
                caseId: row.caseId,
              })
          "
          :shown="(key) => shown(file, key)"
        />
      </Block>
      <!-- 办理时间按公司所在地显示。 -->
      <PersonnelHistory
        :rows="
          entry.records?.map((r) => ({
            action: r.action,
            actor: r.handler,
            at: deskTime(r.at, zone),
          })) ?? []
        "
      />
    </template>
  </PersonnelState>
</template>

<style scoped>
/* 要点里分三段：谁、怎么用工、核对结果。 */
.desk-points {
  display: flex;
  flex-direction: column;
  gap: var(--os-s4);
}

.desk-points-name {
  margin: 0;
  font-size: var(--os-t-lg);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
}
</style>
