<!-- src/frontend/app/src/pages/followup/appointment.vue -->
<!-- 预约记录页：接入 GetMyAppointment API，展示预约门店信息 -->
<template>
  <view class="appointment-page">
    <view class="appointment-header">
      <text class="appointment-header__title">我的预约</text>
    </view>

    <!-- 加载态 -->
    <view v-if="loading" class="appointment-loading">
      <text class="appointment-loading__text">加载中...</text>
    </view>

    <!-- 无预约状态 -->
    <view v-else-if="!appointment || !appointment.hasAppointment" class="appointment-empty">
      <text class="appointment-empty__icon">📅</text>
      <text class="appointment-empty__text">暂无预约记录</text>
      <text class="appointment-empty__hint">
        完成听力筛查后，工作人员会电话回访为您预约门店检测
      </text>
    </view>

    <!-- 有预约状态 -->
    <view v-else class="appointment-card">
      <view class="appointment-card__stripe"></view>
      <view class="appointment-card__header">
        <text class="appointment-card__icon">🏪</text>
        <text class="appointment-card__title">预约门店</text>
      </view>

      <view class="appointment-card__body">
        <view class="appointment-row">
          <text class="appointment-row__label">门店名称</text>
          <text class="appointment-row__value">{{ appointment.storeName || '-' }}</text>
        </view>

        <view v-if="appointment.storeAddress" class="appointment-row">
          <text class="appointment-row__label">门店地址</text>
          <text class="appointment-row__value">{{ appointment.storeAddress }}</text>
        </view>

        <view v-if="appointment.storePhone" class="appointment-row">
          <text class="appointment-row__label">联系电话</text>
          <view class="appointment-row__phone" @tap="callStore(appointment.storePhone!)">
            <text class="appointment-row__value appointment-row__value--link">
              {{ appointment.storePhone }}
            </text>
            <text class="appointment-row__icon">📞</text>
          </view>
        </view>

        <view v-if="appointment.customerServiceQrUrl" class="appointment-qr">
          <text class="appointment-qr__label">客服二维码</text>
          <image
            :src="appointment.customerServiceQrUrl"
            class="appointment-qr__image"
            mode="aspectFit"
          />
        </view>
      </view>

      <view class="appointment-card__footer">
        <text class="appointment-card__footer-text">
          请按时到店，出示核销码完成检测
        </text>
      </view>
    </view>

    <!-- 温馨提示 -->
    <view class="appointment-tip">
      <text class="appointment-tip__h">温馨提示</text>
      <text class="appointment-tip__item">• 如需改期请提前联系工作人员</text>
      <text class="appointment-tip__item">• 到店时请出示核销码</text>
      <text class="appointment-tip__item">• 优惠券到店后可直接抵扣</text>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { fetchMyAppointment } from '@/api/followup'
import type { MyAppointment } from '@/types/followup'

const loading = ref(true)
const appointment = ref<MyAppointment | null>(null)

onMounted(async () => {
  await loadAppointment()
})

async function loadAppointment() {
  loading.value = true
  try {
    const res = await fetchMyAppointment()
    appointment.value = res
  } catch (err) {
    console.error('加载预约信息失败:', err)
    uni.showToast({ title: '加载失败', icon: 'none' })
  } finally {
    loading.value = false
  }
}

/**
 * 拨打门店电话
 */
function callStore(phone: string) {
  uni.makePhoneCall({
    phoneNumber: phone,
    fail: (err) => {
      console.error('拨号失败:', err)
    },
  })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.appointment-page {
  min-height: 100vh;
  background: #f9fafb;
  padding: 32rpx;
}
.appointment-header {
  margin-bottom: 32rpx;
  padding: 0 16rpx;
}
.appointment-header__title {
  font-size: 36rpx;
  font-weight: bold;
  color: #111827;
}
.appointment-loading {
  padding: 120rpx 0;
  text-align: center;
}
.appointment-loading__text {
  font-size: 28rpx;
  color: #9ca3af;
}
.appointment-empty {
  padding: 120rpx 0;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.appointment-empty__icon {
  font-size: 96rpx;
  margin-bottom: 24rpx;
}
.appointment-empty__text {
  font-size: 32rpx;
  color: #6b7280;
  margin-bottom: 12rpx;
}
.appointment-empty__hint {
  font-size: 24rpx;
  color: #9ca3af;
  line-height: 1.6;
  padding: 0 48rpx;
}
.appointment-card {
  background: #fff;
  border-radius: 24rpx;
  padding: 32rpx;
  position: relative;
  overflow: hidden;
  box-shadow: 0 2rpx 12rpx rgba(0, 0, 0, 0.06);
  margin-bottom: 32rpx;
}
.appointment-card__stripe {
  position: absolute;
  top: 0;
  left: 0;
  width: 100%;
  height: 6rpx;
  background: $orange-primary;
}
.appointment-card__header {
  display: flex;
  align-items: center;
  gap: 12rpx;
  margin-bottom: 32rpx;
  padding-bottom: 24rpx;
  border-bottom: 2rpx solid #f3f4f6;
}
.appointment-card__icon {
  font-size: 48rpx;
}
.appointment-card__title {
  font-size: 32rpx;
  font-weight: bold;
  color: #111827;
}
.appointment-card__body {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}
.appointment-row {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
}
.appointment-row__label {
  font-size: 28rpx;
  color: #6b7280;
  flex-shrink: 0;
  margin-right: 24rpx;
}
.appointment-row__value {
  font-size: 28rpx;
  color: #111827;
  text-align: right;
  flex: 1;
}
.appointment-row__value--link {
  color: $orange-primary;
}
.appointment-row__phone {
  display: flex;
  align-items: center;
  gap: 8rpx;
}
.appointment-row__icon {
  font-size: 28rpx;
}
.appointment-qr {
  margin-top: 24rpx;
  padding-top: 24rpx;
  border-top: 2rpx solid #f3f4f6;
  text-align: center;
}
.appointment-qr__label {
  display: block;
  font-size: 24rpx;
  color: #6b7280;
  margin-bottom: 16rpx;
}
.appointment-qr__image {
  width: 200rpx;
  height: 200rpx;
  margin: 0 auto;
}
.appointment-card__footer {
  margin-top: 32rpx;
  padding-top: 24rpx;
  border-top: 2rpx dashed #f3f4f6;
  text-align: center;
}
.appointment-card__footer-text {
  font-size: 24rpx;
  color: #6b7280;
}
.appointment-tip {
  background: #eff6ff;
  border-radius: 20rpx;
  padding: 32rpx;
}
.appointment-tip__h {
  display: block;
  font-size: 28rpx;
  font-weight: bold;
  color: #1d4ed8;
  margin-bottom: 12rpx;
}
.appointment-tip__item {
  display: block;
  font-size: 26rpx;
  color: #1e40af;
  line-height: 1.8;
}
</style>
