<script lang="ts" setup>
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  couponValidityTypeList,
  fetchListActivityCoupons,
  useCreateActivityCoupon,
  useDeleteActivityCoupon,
} from '#/api';

// 当前活动 ID（由父组件打开抽屉时注入）
const activityId = ref(0);
// 优惠券列表及加载态
const coupons = ref<any[]>([]);
const loading = ref(false);

// 创建券 Modal 状态与表单
const showCreate = ref(false);
const creating = ref(false);
const newCoupon = ref<Record<string, any>>({});

// 预览 Modal 状态与当前预览券
const showPreview = ref(false);
const previewCoupon = ref<Record<string, any>>({});

const { mutateAsync: createCoupon } = useCreateActivityCoupon();
const { mutateAsync: deleteCoupon } = useDeleteActivityCoupon();

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    // 抽屉打开时读取注入的活动 ID 并加载该活动下的优惠券
    const data = drawerApi.getData<{ activityId: number }>();
    activityId.value = data?.activityId ?? 0;
    loadCoupons();
  },
});

// 加载当前活动的优惠券列表（命令式拉取，useListActivityCoupons 是 hook 只能在 setup 内用）
async function loadCoupons() {
  loading.value = true;
  try {
    const result = await fetchListActivityCoupons({ id: activityId.value });
    coupons.value = (result as any)?.items ?? [];
  } catch (error) {
    notification.error({ message: (error as any)?.message || '加载失败' });
  } finally {
    loading.value = false;
  }
}

// 打开新建 Modal：重置表单默认值
function openCreate() {
  // 默认固定截止日期 + 关闭无上限开关
  newCoupon.value = { validityType: 'FIXED_DATE', unlimited: false };
  showCreate.value = true;
}

// 无上限开关变更：勾选→issueLimit 置 0；取消→清空待填
function onUnlimitedChange(checked: boolean) {
  newCoupon.value.issueLimit = checked ? 0 : undefined;
}

// 判断某券是否为「无上限」（issueLimit=0）
function isUnlimited(c?: Record<string, any>): boolean {
  return Number(c?.issueLimit) === 0;
}

// 有效期文案：FIXED_DATE 显示截止日期；RELATIVE_DAYS 显示领取后 N 天
function validityText(c?: Record<string, any>): string {
  if (!c) return '-';
  if (c.validityType === 'FIXED_DATE') {
    return c.validUntil
      ? `有效期至 ${String(c.validUntil).slice(0, 10)}`
      : '有效期至 -';
  }
  if (c.validityType === 'RELATIVE_DAYS') {
    return `领取后 ${c.validDays ?? 0} 天有效`;
  }
  return '-';
}

// 前端校验（有效期二选一 ACT-R50；上限放宽：无上限=0 合法）
function validateCoupon(c: Record<string, any>): null | string {
  if (!c.name) return '券名必填';
  if (!c.benefitDesc) return '面额/权益说明必填';
  const hasUntil = !!c.validUntil;
  const hasDays = !!c.validDays && c.validDays > 0;
  if (hasUntil && hasDays) return '有效期类型只能二选一';
  if (c.validityType === 'FIXED_DATE' && !hasUntil) return '固定截止日期必填';
  if (
    c.validityType === 'RELATIVE_DAYS' &&
    (!hasDays || c.validDays < 1 || c.validDays > 365)
  ) {
    return '领取后N天须在1~365';
  }
  // 未勾选无上限时，总发放上限须 ≥1
  if (!c.unlimited && (!c.issueLimit || c.issueLimit < 1))
    return '发放上限须≥1';
  return null;
}

// 确认创建：校验通过后组装载荷提交
async function handleCreate() {
  const err = validateCoupon(newCoupon.value);
  if (err) {
    // 校验失败仅提示，不关闭 Modal
    notification.warning({ message: err });
    return;
  }
  // 剔除前端开关字段；勾选无上限则 issueLimit 强制 0
  const { unlimited, ...rest } = newCoupon.value;
  const data = { ...rest };
  if (unlimited) data.issueLimit = 0;
  creating.value = true;
  try {
    await createCoupon({ id: activityId.value, data });
    notification.success({ message: '创建成功' });
    showCreate.value = false;
    newCoupon.value = {};
    await loadCoupons();
  } catch (error) {
    notification.error({ message: (error as any)?.message || '创建失败' });
  } finally {
    creating.value = false;
  }
}

// 打开预览 Modal
function openPreview(record: Record<string, any>) {
  previewCoupon.value = record;
  showPreview.value = true;
}

// 删除优惠券（逻辑删除，不回收已发放券）
async function handleDelete(couponId: number) {
  try {
    await deleteCoupon({ id: activityId.value, couponId });
    notification.success({ message: '删除成功' });
    await loadCoupons();
  } catch (error) {
    notification.error({ message: (error as any)?.message || '删除失败' });
  }
}
</script>

<template>
  <Drawer title="优惠券管理" class="w-[720px]" :footer="false">
    <div class="mb-4">
      <a-button type="primary" @click="openCreate">新建优惠券</a-button>
    </div>

    <a-table
      :data-source="coupons"
      :loading="loading"
      row-key="id"
      size="small"
      :pagination="false"
    >
      <a-table-column title="券名" data-index="name" />
      <a-table-column title="权益" data-index="benefitDesc" :ellipsis="true" />
      <a-table-column title="有效期" :width="160">
        <template #default="{ record }">{{ validityText(record) }}</template>
      </a-table-column>
      <a-table-column title="总发放上限" :width="110">
        <template #default="{ record }">
          <a-tag v-if="isUnlimited(record)" color="green">无上限</a-tag>
          <span v-else>{{ record.issueLimit }}</span>
        </template>
      </a-table-column>
      <a-table-column title="操作" :width="120">
        <template #default="{ record }">
          <a-button type="link" size="small" @click="openPreview(record)">
            预览
          </a-button>
          <a-popconfirm
            title="删除不回收已发放券。确认？"
            @confirm="handleDelete(record.id)"
          >
            <a-button danger size="small" type="link">删除</a-button>
          </a-popconfirm>
        </template>
      </a-table-column>
    </a-table>

    <!-- 新建优惠券 Modal（独立模态框承载创建表单，竖向布局） -->
    <a-modal
      v-model:open="showCreate"
      title="新建优惠券"
      :width="560"
      ok-text="确认创建"
      cancel-text="取消"
      :confirm-loading="creating"
      @ok="handleCreate"
    >
      <a-form layout="vertical">
        <a-form-item label="券名">
          <a-input
            v-model:value="newCoupon.name"
            placeholder="请输入优惠券名称"
            :maxlength="30"
            allow-clear
          />
        </a-form-item>
        <a-form-item label="权益说明">
          <a-textarea
            v-model:value="newCoupon.benefitDesc"
            :rows="3"
            :maxlength="100"
            placeholder="请输入面额/权益说明（支持换行）"
            allow-clear
          />
        </a-form-item>
        <a-form-item label="有效期类型">
          <a-select
            v-model:value="newCoupon.validityType"
            :options="couponValidityTypeList"
            placeholder="请选择有效期类型"
          />
        </a-form-item>
        <a-form-item
          v-if="newCoupon.validityType === 'FIXED_DATE'"
          label="固定截止日期"
        >
          <a-date-picker v-model:value="newCoupon.validUntil" class="w-full" />
        </a-form-item>
        <a-form-item
          v-if="newCoupon.validityType === 'RELATIVE_DAYS'"
          label="领取后有效天数"
        >
          <a-input-number
            v-model:value="newCoupon.validDays"
            :min="1"
            :max="365"
            class="w-full"
          />
        </a-form-item>
        <a-form-item label="总发放上限">
          <div class="flex items-center gap-3">
            <a-input-number
              v-model:value="newCoupon.issueLimit"
              :min="1"
              :disabled="newCoupon.unlimited"
              class="w-40"
              placeholder="≥1"
            />
            <a-switch
              v-model:checked="newCoupon.unlimited"
              @change="onUnlimitedChange"
            />
            <span class="text-gray-500">无上限</span>
          </div>
          <div class="mt-1 text-xs text-gray-400">
            该券可发放的总张数上限；当前需求无"每次发放上限"，此为总量控制。勾选"无上限"则不限总量。
          </div>
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 优惠券预览 Modal（只读展示） -->
    <a-modal
      v-model:open="showPreview"
      title="优惠券预览"
      :width="480"
      :footer="null"
    >
      <a-descriptions :column="1" bordered size="small">
        <a-descriptions-item label="券名">
          {{ previewCoupon.name || '-' }}
        </a-descriptions-item>
        <a-descriptions-item label="权益说明">
          <div class="whitespace-pre-wrap">
            {{ previewCoupon.benefitDesc || '-' }}
          </div>
        </a-descriptions-item>
        <a-descriptions-item label="有效期">
          {{ validityText(previewCoupon) }}
        </a-descriptions-item>
        <a-descriptions-item label="总发放上限">
          <a-tag v-if="isUnlimited(previewCoupon)" color="green">无上限</a-tag>
          <span v-else>{{ previewCoupon.issueLimit }}</span>
        </a-descriptions-item>
      </a-descriptions>
    </a-modal>
  </Drawer>
</template>
