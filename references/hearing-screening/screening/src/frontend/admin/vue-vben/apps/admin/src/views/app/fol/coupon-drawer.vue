<!--
  FOL 券发放抽屉（任务 0003）
  FOL-06/M2：候选券卡片（已发放/上限置灰）+ 已发放券列表 + 发放 Popconfirm 确认
  契约：fol-api-and-sequence.md §2.9 发放 / §2.10 已发放 / §2.11 候选券 / §6 错误码
-->
<script lang="ts" setup>
import type { CouponIssue, IssuableCoupon } from '#/api';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  couponStatusToColor,
  couponStatusToName,
  fetchFollowup,
  fetchListIssuableCoupons,
  fetchListIssuedCoupons,
  useIssueCoupon,
} from '#/api';
import { queryClient } from '#/plugins/vue-query';

const subjectRecordId = ref(0);
const activityId = ref(0);
const loading = ref(false);
const issuing = ref(false);

// 候选券 + 已发放券
const issuable = ref<IssuableCoupon[]>([]);
const issued = ref<CouponIssue[]>([]);

const { mutateAsync: issueCoupon } = useIssueCoupon();

// 已发放 couponId 集合（判定"已领取"置灰，R39 每人每券一张）
const issuedCouponIds = computed(
  () => new Set(issued.value.map((c) => c.couponId)),
);

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen) {
    if (!isOpen) {
      resetState();
      return;
    }
    const data = drawerApi.getData<{ subjectRecordId: number }>();
    if (data?.subjectRecordId) {
      subjectRecordId.value = data.subjectRecordId;
      loadDetailAndCoupons(data.subjectRecordId);
    }
  },
});

// 取详情（journey.activityId，名单行不含该字段）→ 加载候选券 + 已发放券
async function loadDetailAndCoupons(recordId: number) {
  loading.value = true;
  try {
    const detail = await fetchFollowup({ subjectRecordId: recordId });
    const journeyActivityId = detail?.journey?.activityId ?? 0;
    if (!journeyActivityId) {
      notification.warning({ message: '未能获取活动信息，无法加载候选券' });
      issuable.value = [];
      issued.value = [];
      return;
    }
    activityId.value = journeyActivityId;
    await loadAll(recordId, journeyActivityId);
  } catch {
    issuable.value = [];
    issued.value = [];
  } finally {
    loading.value = false;
  }
}

// 并行加载候选券 + 已发放券
async function loadAll(recordId: number, couponActivityId: number) {
  loading.value = true;
  try {
    const [issuableResp, issuedResp] = await Promise.all([
      fetchListIssuableCoupons({ activityId: couponActivityId }),
      fetchListIssuedCoupons({ subjectRecordId: recordId }),
    ]);
    issuable.value = issuableResp?.items ?? [];
    issued.value = issuedResp?.items ?? [];
  } catch {
    issuable.value = [];
    issued.value = [];
  } finally {
    loading.value = false;
  }
}

// 候选券是否可发放（未达上限 + 未领取）
function canIssue(c: IssuableCoupon): boolean {
  // issueLimit=0 视为无上限，不触达上限；仅有限额券发满才置灰
  const limit = c.issueLimit ?? 0;
  const reachedLimit = limit > 0 && (c.issuedCount ?? 0) >= limit;
  const alreadyIssued = issuedCouponIds.value.has(c.couponId);
  return !reachedLimit && !alreadyIssued;
}

// 置灰原因文案
function disabledReason(c: IssuableCoupon): string {
  if (issuedCouponIds.value.has(c.couponId)) return '已领取';
  // 限额券发满才显示「已达上限」；无上限(issueLimit=0)永不达上限
  const limit = c.issueLimit ?? 0;
  if (limit > 0 && (c.issuedCount ?? 0) >= limit) return '已达上限';
  return '';
}

// 有效期文案（FIXED_DATE 显示 validUntil；RELATIVE_DAYS 显示 validDays 天）
function validityText(c: IssuableCoupon): string {
  if (c.validityType === 'FIXED_DATE') {
    return c.validUntil ? `有效期至 ${formatTs(c.validUntil)}` : '有效期至 -';
  }
  if (c.validityType === 'RELATIVE_DAYS') {
    return `领取后 ${c.validDays ?? 0} 天有效`;
  }
  return '-';
}

// 发放（Popconfirm 确认后触发）
async function handleIssue(couponId: number) {
  issuing.value = true;
  try {
    await issueCoupon({
      subjectRecordId: subjectRecordId.value,
      couponId,
    });
    notification.success({ message: '发放成功' });
    // 刷新候选券 + 已发放 + 名单（发放计数/状态可能联动）
    await loadAll(subjectRecordId.value, activityId.value);
    queryClient.invalidateQueries({ queryKey: ['listFollowups'] });
  } catch (error) {
    notification.error({ message: (error as any)?.message || '发放失败' });
  } finally {
    issuing.value = false;
  }
}

// Timestamp（{seconds,nanos} | string | Date）→ 展示串
function formatTs(ts: any): string {
  if (!ts) return '-';
  const ms =
    typeof ts === 'object' && ts?.seconds
      ? ts.seconds * 1000
      : new Date(ts).getTime();
  if (!ms) return '-';
  const d = new Date(ms);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function resetState() {
  subjectRecordId.value = 0;
  activityId.value = 0;
  issuable.value = [];
  issued.value = [];
}
</script>

<template>
  <Drawer title="优惠券发放" class="w-[640px]" :loading="loading">
    <div class="space-y-6 p-2">
      <!-- 可发放券 -->
      <div>
        <div class="mb-3 flex items-center justify-between">
          <span class="font-medium">可发放券</span>
          <span class="text-xs text-gray-400">每人每券限一张</span>
        </div>
        <a-spin :spinning="loading">
          <a-empty
            v-if="issuable.length === 0"
            description="该活动暂无可发放的优惠券"
          />
          <a-row v-else :gutter="[12, 12]">
            <a-col v-for="c in issuable" :key="c.couponId" :span="12">
              <a-card size="small" :title="c.name ?? '-'">
                <div class="space-y-2 text-sm">
                  <div class="text-gray-600">{{ c.benefitDesc ?? '-' }}</div>
                  <div class="text-xs text-gray-400">{{ validityText(c) }}</div>
                  <div class="flex items-center justify-between">
                    <a-tag color="blue">
                      已发放 {{ c.issuedCount ?? 0 }}/{{
                        (c.issueLimit ?? 0) === 0
                          ? '无上限'
                          : (c.issueLimit ?? 0)
                      }}
                    </a-tag>
                    <a-tag v-if="!canIssue(c)" color="default">
                      {{ disabledReason(c) }}
                    </a-tag>
                  </div>
                  <div class="pt-1">
                    <a-popconfirm
                      title="该券每人限领一张。确认发放？"
                      ok-text="确认发放"
                      cancel-text="取消"
                      :disabled="!canIssue(c)"
                      @confirm="handleIssue(c.couponId ?? 0)"
                    >
                      <a-button
                        type="primary"
                        size="small"
                        :disabled="!canIssue(c)"
                        :loading="issuing"
                      >
                        发放
                      </a-button>
                    </a-popconfirm>
                  </div>
                </div>
              </a-card>
            </a-col>
          </a-row>
        </a-spin>
      </div>

      <a-divider />

      <!-- 已发放券 -->
      <div>
        <div class="mb-3 font-medium">已发放券（{{ issued.length }}）</div>
        <a-empty v-if="issued.length === 0" description="暂未发放" />
        <div v-else class="space-y-2">
          <a-card
            v-for="i in issued"
            :key="i.id"
            size="small"
            class="!bg-gray-50"
          >
            <div class="flex items-center justify-between">
              <div>
                <div class="font-medium">{{ i.couponName ?? '-' }}</div>
                <div class="text-xs text-gray-400">
                  {{ i.benefitDesc ?? '-' }}
                </div>
                <div class="mt-1 text-xs text-gray-500">
                  有效期 {{ formatTs(i.validFrom) }} ~
                  {{ formatTs(i.validUntil) }}
                </div>
              </div>
              <div class="text-right">
                <a-tag :color="couponStatusToColor(i.status)">
                  {{ couponStatusToName(i.status) }}
                </a-tag>
                <div class="mt-1 text-xs text-gray-400">
                  {{ formatTs(i.issuedAt) }}
                </div>
              </div>
            </div>
            <!-- 券二维码（CV-04，CV-R24 缩略图+点击放大；CV-R26 USED/EXPIRED 仍展示作历史凭证） -->
            <div v-if="i.verifyQrImageUrl" class="mt-2 flex justify-end">
              <a-image
                :src="i.verifyQrImageUrl"
                :width="80"
                :preview="{ src: i.verifyQrImageUrl }"
              />
            </div>
            <div
              v-else-if="i.verifyCode"
              class="mt-2 text-right text-xs text-gray-400"
            >
              券码 {{ i.verifyCode }}
            </div>
          </a-card>
        </div>
      </div>
    </div>
  </Drawer>
</template>
