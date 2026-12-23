<!--
  医生端言语检测录入页面（计划 367700 任务 0009 建；计划 203834 任务 0014 改造）
  按本场次测试组合动态渲染，左右耳分栏

  改造缘由：原页面两个 itemId 与 comboId 全部硬编码为 0，后端
  validateBatchSaveRequest 对 comboId==0 直接 400，saveItems 又要求 itemId 必须
  在本场次组合内——该页保存从未成功过。且原「备注」字段塞进 valueStr 与 valueNum
  一同提交，而后端 buildNumberWrite 对 NUMBER 条目只取 valueNum，备注会被静默丢弃。
  现改为按组合下发的条目定义渲染：条目有什么就录什么，不再凭空造字段。
-->
<script setup lang="ts">
import type { EntryComboItem } from '../../_shared/test-entry/helpers';

import { computed, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Icon } from '@iconify/vue';
import { message } from 'ant-design-vue';

import { useGetDoctorSubject, useSaveDoctorTestResults } from '#/api';

import { useSubjectTestEntry } from '../../_shared/test-entry/use-subject-entry';
import DoctorSubjectCard from '../components/DoctorSubjectCard.vue';

// 言语测试类型编码（TST 目录内置类型，服务端据此过滤本场次条目）
const SPEECH_TYPE_CODE = 'SPEECH';

// 侧别展示配置（左右耳分栏配色沿用原页面视觉）
const SIDE_STYLES: Record<string, { cls: string; title: string }> = {
  LEFT: { cls: 'border-blue-200 bg-blue-50 text-blue-700', title: '左耳' },
  NONE: { cls: 'border-gray-200 bg-gray-50 text-gray-700', title: '通用' },
  RIGHT: { cls: 'border-red-200 bg-red-50 text-red-700', title: '右耳' },
};

const route = useRoute();
const router = useRouter();

// 受试者 ID
const subjectId = computed(() => Number(route.params.subjectId));
const { data: subject, isPending: subjectLoading } = useGetDoctorSubject({
  id: subjectId.value,
});

// 受试者不存在
const subjectNotFound = computed(() => {
  return !subjectLoading.value && subjectId.value > 0 && !subject.value;
});

// 条目定义/回填/校验/组装全链走共享组合式（与耳镜页同源）
const {
  collectSaveItems,
  comboId,
  emptyItemsText,
  entryItems,
  itemsLoading,
  model,
  sideGroups,
} = useSubjectTestEntry(subjectId, SPEECH_TYPE_CODE);

// 侧别样式（未知侧别回退通用样式）
function sideStyle(side: string) {
  return SIDE_STYLES[side] ?? SIDE_STYLES.NONE!;
}

// ENUM 条目的下拉选项（取条目目录定义，值为服务端校验锚点）
function enumOptions(def: EntryComboItem) {
  return (def.item?.enumOptions ?? []).map((o) => ({
    label: o.label,
    value: o.value,
  }));
}

// 条目标签：带单位提示（SRS 为百分比，条目 unit 为准）
function itemLabel(def: EntryComboItem): string {
  const unit = def.item?.unit;
  return unit ? `${def.item?.name} (${unit})` : (def.item?.name ?? '');
}

// —— 保存 ——

const { mutateAsync: saveTestResults } = useSaveDoctorTestResults();
const saving = ref(false);

async function handleSave() {
  // 校验与载荷组装走共享组合式（含未绑组合/未录内容的拦截）
  const { error, items } = collectSaveItems();
  if (error || !items) {
    message.warning(error);
    return;
  }
  saving.value = true;
  try {
    await saveTestResults({
      subjectId: subjectId.value,
      comboId: comboId.value,
      lockVersion: subject.value?.lockVersion ?? 0,
      items,
    });
    message.success('保存成功');
    router.push('/doctor/dashboard');
  } catch (error_: any) {
    // 展示后端业务文案（乐观锁冲突/换绑等需要医生看到具体原因）
    message.error(error_?.message || '保存失败，请重试');
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <div class="doctor-speech p-6">
    <!-- 顶部导航 -->
    <div class="mb-6 flex items-center justify-between">
      <a-button type="text" @click="router.back()">
        <Icon icon="mdi:arrow-left" class="mr-2" />
        返回
      </a-button>
      <h2 class="text-xl font-bold">言语检测</h2>
      <div></div>
    </div>

    <!-- 受试者信息卡片 -->
    <DoctorSubjectCard
      :loading="subjectLoading"
      :not-found="subjectNotFound"
      :subject="subject"
    />

    <!-- 检测数据录入：条目定义来自本场次测试组合，非页面硬编码 -->
    <a-card title="言语测试" class="mb-6">
      <a-spin v-if="itemsLoading" tip="加载检测条目..." />
      <a-empty
        v-else-if="entryItems.length === 0"
        :description="emptyItemsText"
      />
      <div v-else class="grid grid-cols-2 gap-6">
        <!-- 按侧别分栏（条目 side 为准；无侧别条目归入通用栏） -->
        <div
          v-for="group in sideGroups"
          :key="group.side"
          class="rounded-lg border-2 p-4"
          :class="sideStyle(group.side).cls"
        >
          <h4 class="mb-4 text-lg font-semibold">
            {{ sideStyle(group.side).title }}
          </h4>
          <a-form layout="vertical">
            <a-form-item
              v-for="def in group.items"
              :key="def.item?.id"
              :label="itemLabel(def)"
            >
              <!-- 控件矩阵：NUMBER/ENUM/TEXT，与后端校验矩阵一一对应 -->
              <a-input-number
                v-if="def.item?.dataType === 'NUMBER'"
                v-model:value="model(def).valueNum"
                :max="def.item?.valueMax"
                :min="def.item?.valueMin"
                :precision="def.item?.decimals ?? 0"
                class="w-full"
                size="large"
              />
              <a-select
                v-else-if="def.item?.dataType === 'ENUM'"
                v-model:value="model(def).valueStr"
                :options="enumOptions(def)"
                allow-clear
                placeholder="请选择"
              />
              <a-textarea
                v-else
                v-model:value="model(def).valueStr"
                :maxlength="def.item?.textMaxLen ?? 200"
                :rows="3"
                allow-clear
                placeholder="请输入"
              />
            </a-form-item>
          </a-form>
        </div>
      </div>
    </a-card>

    <!-- 操作按钮 -->
    <div class="flex justify-end gap-4">
      <a-button @click="router.back()">取消</a-button>
      <a-button
        type="primary"
        :loading="saving"
        :disabled="entryItems.length === 0"
        @click="handleSave"
      >
        确认并提交数据
      </a-button>
    </div>
  </div>
</template>

<style scoped>
.doctor-speech {
  min-height: calc(100vh - 64px);
}

/* 修复按钮内 Icon 组件垂直排列问题 */
.ant-btn .iconify {
  display: inline-block !important;
  vertical-align: middle;
}
</style>
