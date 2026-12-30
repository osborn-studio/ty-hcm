<script setup lang="ts">
// 入职审批按当前待办读取独立核验资料和已获准原件。
import type { Comparison } from './comparison';
import type { Entry, Ticket } from './desk';

import { onMounted, shallowRef } from 'vue';

import { personnelMessage, usePersonnel } from '#/api';

import {
  PersonnelHistory,
  PersonnelPhoto,
  PersonnelState,
  PersonnelSteps,
} from '../shared';
import { currentTicket, entryChecks, exemption } from './comparison';
import { deskTime, entryFields, entryPhotos, target } from './desk';
import Fields from './fields.vue';
import { t } from './labels';
import { workFields } from './registry';
import ReviewChecks from './review-checks.vue';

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
    error.value = personnelMessage(error_);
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
      <Fields title="arrangement" :values="workFields(entry)" />
      <Fields
        title="headcount"
        :values="{
          seat: entry.arrangement?.seat,
          balance: entry.arrangement?.balance,
          exemptReason: exemption(detail, entry.arrangement?.exemptReason),
        }"
      />
      <ReviewChecks :detail="detail" entry />
      <Fields
        title="identity"
        :values="{
          ...entryFields(entry),
          ...entryChecks(detail),
          bankVerified:
            entryFields(entry).bankVerified || entryChecks(detail).bankVerified,
        }"
      />
      <!-- 身份证件独立绘制，登记表和其他材料不显示原件入口。 -->
      <section v-if="photos?.files.length">
        <h3 class="mb-3 font-semibold">{{ t('photos') }}</h3>
        <div class="grid grid-cols-2 gap-3">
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
        </div>
      </section>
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
