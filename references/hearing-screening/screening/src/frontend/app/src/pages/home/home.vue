<template>
  <view class="home-page">
    <!-- 顶部横幅 -->
    <view class="home-banner">
      <view class="home-banner__inner">
        <view class="home-banner__content">
          <text class="home-banner__title">{{ isLoggedIn ? '欢迎回来' : '听力健康服务' }}</text>
          <!-- [隐藏-20261015-门店收口] 未登录副标题暂时隐藏（计划350281）；重开=删除下一行并取消注释下方原行 -->
          <!-- <text class="home-banner__desc">{{ isLoggedIn ? displayName : '扫码签到·查看优惠券·预约门店' }}</text> -->
          <text class="home-banner__desc">{{ isLoggedIn ? displayName : '' }}</text>
        </view>
        <view class="home-banner__emoji">🏠</view>
      </view>
    </view>

    <!-- 未登录提示条 -->
    <view v-if="!isLoggedIn" class="home-login-bar" @tap="goLogin">
      <text class="home-login-bar__text">点击登录，解锁全部功能</text>
      <text class="home-login-bar__arrow">›</text>
    </view>

    <!-- 主内容区 -->
    <view class="home-content">
      <!-- 扫码入口 -->
      <view class="home-section">
        <view class="home-scan-btns">
          <button class="home-scan-inline-btn home-scan-inline-btn--activity" @tap="handleScanActivity">
            <text class="home-scan-inline-btn__icon">🎪</text>
            <text>扫活动码</text>
          </button>
          <!-- [隐藏-20261015-门店收口] 扫门店码入口暂时隐藏（计划350281）；重开=取消注释下方按钮 -->
          <!-- <button class="home-scan-inline-btn home-scan-inline-btn--store" @tap="handleScanStore">
            <text class="home-scan-inline-btn__icon">🏪</text>
            <text>扫门店码</text>
          </button> -->
        </view>
      </view>

      <!-- [隐藏-20261015-门店收口] 功能入口卡片（核销码/优惠券/预约三入口）暂时隐藏（计划350281）；重开=取消注释下方原始段落 -->
      <!-- <view class="home-section">
        <view class="home-entries">
          <view class="home-entry-card" @tap="goVerifyCode">
            <text class="home-entry-card__icon">🔑</text>
            <text class="home-entry-card__title">核销码</text>
          </view>
          <view class="home-entry-card" @tap="goCouponList">
            <text class="home-entry-card__icon">🎫</text>
            <text class="home-entry-card__title">优惠券</text>
            <view v-if="couponCount > 0" class="home-entry-card__badge">
              {{ couponCount }}
            </view>
          </view>
          <view class="home-entry-card" @tap="goAppointment">
            <text class="home-entry-card__icon">📅</text>
            <text class="home-entry-card__title">预约</text>
          </view>
        </view>
      </view> -->

      <!-- [隐藏-20261015-门店收口] 归属门店板块（含切换门店/门店卡片/空态）暂时隐藏（计划350281）；重开=取消注释下方原始段落 -->
      <!-- <view class="home-section">
        <view class="home-card">
          <view class="home-card__header">
            <text class="home-card__title">归属门店</text>
            <text v-if="homeStore" class="home-card__link" @tap="goStoreList">切换门店</text>
          </view>
          <view v-if="homeStore" class="home-store-card" @tap="goStoreDetail">
            <view class="home-store-card__main">
              <text class="home-store-card__name">{{ homeStore.name }}</text>
              <text v-if="homeStoreDistance" class="home-store-card__distance">
                📍 {{ homeStoreDistance }}
              </text>
            </view>
            <text class="home-store-card__arrow">›</text>
          </view>
          <view v-else class="home-store-empty">
            <text class="home-store-empty__text">
              {{ locationError || '未设置归属门店' }}
            </text>
            <text class="home-store-empty__link" @tap="goStoreList">手动选择门店</text>
          </view>
        </view>
      </view> -->

      <!-- 筛查记录列表 -->
      <view class="home-section">
        <view class="home-card">
          <text class="home-card__title">筛查记录</text>
          <view v-if="recordsLoading" class="home-loading">
            <text>加载中...</text>
          </view>
          <view v-else-if="recordsStore.records.length === 0" class="home-empty">
            <text class="home-empty__text">{{ isLoggedIn ? '暂无筛查记录' : '登录后查看筛查记录' }}</text>
          </view>
          <view v-else class="home-record-list">
            <view
              v-for="record in recordsStore.records"
              :key="record.subjectId"
              class="home-record-item"
            >
              <view class="home-record-item__main">
                <text class="home-record-item__title">{{ record.activityName || '未知活动' }}</text>
                <text class="home-record-item__date">{{ formatDate(record.activityStartDate) }}</text>
                <view class="home-record-item__meta">
                  <text
                    class="home-record-item__status"
                    :class="getStatusClass(record.journeyStatus)"
                  >
                    {{ getStatusName(record.journeyStatus) }}
                  </text>
                  <text v-if="record.levelName" class="home-record-item__level">
                    {{ record.levelName }}
                  </text>
                </view>
              </view>
              <view class="home-record-item__actions">
                <text
                  v-if="record.hasAnswer"
                  class="home-record-item__link"
                  @tap="goReport(record.subjectId)"
                >
                  查看报告
                </text>
                <text
                  v-if="record.screeningLocation?.latitude"
                  class="home-record-item__link"
                  @tap="goLocation(record)"
                >
                  查看地点
                </text>
              </view>
            </view>
          </view>
        </view>
      </view>

      <!-- 退出登录（仅已登录显示） -->
      <view v-if="isLoggedIn" class="home-section">
        <button class="home-logout-btn" @tap="handleLogout">退出登录</button>
      </view>
    </view>
  </view>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { onShow, onPullDownRefresh } from '@dcloudio/uni-app'
import { useUserStore } from '@/stores/user'
import { useSurveyStore } from '@/stores/survey'
import { useRecordsStore } from '@/stores/records'
import { reLaunchWithRetry, routeBySurveyState, ROUTE } from '@/utils/router'
import { haversineDistance, formatDistance } from '@/utils/geo'
import { parseScanResult, ScanResultType, scanCode } from '@/utils/scan'
import { fetchStore, recordStoreVisit } from '@/api/stores'
import { fetchMyCoupons } from '@/api/followup'
import type { StoreInfo } from '@/types/stores'
import type { SubjectRecord } from '@/types/subjects'

const userStore = useUserStore()
const surveyStore = useSurveyStore()
const recordsStore = useRecordsStore()

const isLoggedIn = computed(() => !!userStore.token)
const displayName = computed(() => userStore.userInfo?.name || '微信用户')

// 优惠券数量角标
const couponCount = ref(0)
// 记录加载状态（本地控制，未登录时不走 recordsStore.loading）
const recordsLoading = ref(false)

// 归属门店
const homeStore = ref<StoreInfo | null>(null)
const homeStoreDistance = ref('')
const locationError = ref('')

// ============ 登录拦截 ============
/** 确保已登录，未登录跳登录页 */
function ensureLoggedIn(): boolean {
  if (!isLoggedIn.value) {
    uni.showToast({ title: '请先登录', icon: 'none', duration: 1500 })
    setTimeout(() => {
      uni.navigateTo({ url: '/pages/login/login' })
    }, 300)
    return false
  }
  return true
}

// 跳转登录页
function goLogin() {
  uni.navigateTo({ url: '/pages/login/login' })
}

// 状态映射（10 态）
const STATUS_MAP: Record<string, { name: string; class: string }> = {
  REGISTERED: { name: '已登记', class: 'status-gray' },
  SURVEYED: { name: '已问卷', class: 'status-blue' },
  TESTING: { name: '检测中', class: 'status-blue' },
  TESTED: { name: '已检测', class: 'status-blue' },
  REPORTED: { name: '已报告', class: 'status-green' },
  PENDING_FOLLOW_UP: { name: '待回访', class: 'status-orange' },
  RESERVED: { name: '已预约', class: 'status-green' },
  VERIFIED: { name: '已核销', class: 'status-green' },
  PURCHASED: { name: '已购机', class: 'status-green' },
  CLOSED: { name: '已关闭', class: 'status-gray' },
}

function getStatusName(status: string): string {
  return STATUS_MAP[status]?.name || status
}

function getStatusClass(status: string): string {
  return STATUS_MAP[status]?.class || 'status-gray'
}

function formatDate(dateStr: string): string {
  if (!dateStr) return ''
  try {
    const date = new Date(dateStr)
    return `${date.getFullYear()}.${date.getMonth() + 1}.${date.getDate()}`
  } catch {
    return ''
  }
}

// onShow：检查分流 → 尝试拉数据（失败静默）
// 自动分流**只补一种断点**：问卷已提交但知情同意未完成（中途退出/杀进程后重入）。
// 已同意态不再自动跳结果页——结果页由 consent.vue 一跳直达；
// 若此处仍跳，用户从结果页点「完成」回首页会被立刻弹回，形成死循环，
// 且连续 reLaunch 重建页面栈正是「移步检测室页白屏、刷新才展示」的诱因（计划 203834 任务 0002）。
onShow(async () => {
  // 扫码入场（App onLaunch/onShow 置位的一次性标志）→ 仅本次允许全量分流：
  // 已提交直达结果页/同意页、已签到进作答链、其余进签到页（计划 942720）。
  // 标志读取即清零，普通回首页（结果页「完成」等）不触发，反死循环设计保持不变；
  // 未登录不消费标志，登录回跳后的下一次 onShow 再分流（凭证跨登录不丢，RR-F04）
  if (isLoggedIn.value && surveyStore.consumeEntryPending()) {
    const target = routeBySurveyState(surveyStore.routeState(true))
    if (target && target !== ROUTE.HOME) {
      // 冷启动 onShow 里直接 reLaunch 偶发 fail timeout 白屏，统一走重试收口（942720 加固）
      reLaunchWithRetry(target)
      return
    }
  }

  // 已登录 + 该走的作答流程已走完（已提交答卷，或本活动本就无问卷）+ 欠同意 → 补跳同意页
  const surveyDone = surveyStore.submitted || (!!surveyStore.subjectId && !surveyStore.hasQuestionnaire)
  if (isLoggedIn.value && surveyDone && !surveyStore.consented) {
    // 入参统一走 routeState 组装口径（subjectId 带归属活动校验，行为与原展开写法等价）
    const target = routeBySurveyState(surveyStore.routeState(isLoggedIn.value))
    if (target && target !== ROUTE.HOME) {
      reLaunchWithRetry(target)
      return
    }
  }

  // 尝试加载数据（未登录时 API 会 401，静默失败显示空态）
  await loadHomeData()
})

// 下拉刷新（仅已登录生效）
onPullDownRefresh(async () => {
  if (!isLoggedIn.value) {
    uni.stopPullDownRefresh()
    return
  }
  await loadHomeData()
  uni.stopPullDownRefresh()
})

// 加载首页数据（未登录时仅读本地缓存，不调 API）
async function loadHomeData() {
  // 读门店缓存（本地，不需要登录）
  loadHomeStoreCache()

  // 以下需要登录才能调 API
  if (!isLoggedIn.value) return

  recordsLoading.value = true
  try {
    // GPS 定位（24h 缓存）
    await tryGetLocation()

    // 拉取记录（失败静默）
    try {
      await recordsStore.loadRecords()
    } catch {
      // 静默
    }

    // 拉取优惠券数量（失败静默）
    await loadCouponCount()
  } finally {
    recordsLoading.value = false
  }
}

// GPS 定位
async function tryGetLocation() {
  const cached = uni.getStorageSync('userLocation')
  const now = Date.now()
  const ttl = 24 * 60 * 60 * 1000 // 24h

  if (cached?.timestamp && now - cached.timestamp < ttl) {
    // 缓存有效，直接用
    return
  }

  try {
    const res: any = await new Promise((resolve, reject) => {
      uni.getLocation({
        type: 'gcj02',
        success: resolve,
        fail: reject,
      })
    })
    uni.setStorageSync('userLocation', {
      latitude: res.latitude,
      longitude: res.longitude,
      timestamp: now,
    })
  } catch (err: any) {
    console.warn('[Home] getLocation failed:', err)
    locationError.value = '无法获取位置'
  }
}

// 读门店缓存
function loadHomeStoreCache() {
  const storeId = uni.getStorageSync('homeStoreId')
  const store = uni.getStorageSync('homeStore')
  if (storeId && store) {
    homeStore.value = store
    // 计算距离
    const loc = uni.getStorageSync('userLocation')
    if (loc?.latitude && loc?.longitude && store.latitude && store.longitude) {
      const meters = haversineDistance(
        loc.latitude,
        loc.longitude,
        store.latitude,
        store.longitude,
      )
      homeStoreDistance.value = formatDistance(meters)
    }
  }
}

// 加载优惠券数量（用于角标）
async function loadCouponCount() {
  try {
    const res = await fetchMyCoupons()
    couponCount.value = res.items?.filter((c) => c.status === 'ISSUED').length || 0
  } catch {
    couponCount.value = 0
  }
}

// 扫码签到 — 活动码专用（需登录）
async function handleScanActivity() {
  if (!ensureLoggedIn()) return

  const content = await scanCode()
  if (!content) return

  const parsed = parseScanResult(content)

  if (parsed.type === ScanResultType.ACTIVITY) {
    await handleActivityCode(parsed.activityCode!, parsed.vc)
  } else if (parsed.type === ScanResultType.STORE) {
    // 用户用活动码按钮扫了门店码 → 友好提示
    uni.showModal({
      title: '提示',
      content: '这是门店码，请使用"扫门店码"按钮',
      showCancel: false,
    })
  } else {
    uni.showToast({ title: '无法识别的活动码', icon: 'none' })
  }
}

// 扫码到店 — 门店码专用（需登录）
async function handleScanStore() {
  if (!ensureLoggedIn()) return

  const content = await scanCode()
  if (!content) return

  const parsed = parseScanResult(content)

  if (parsed.type === ScanResultType.STORE) {
    await handleStoreQrCode(parsed.storeId!)
  } else if (parsed.type === ScanResultType.ACTIVITY) {
    // 用户用门店码按钮扫了活动码 → 友好提示
    uni.showModal({
      title: '提示',
      content: '这是活动码，请使用"扫活动码"按钮',
      showCancel: false,
    })
  } else {
    uni.showToast({ title: '无法识别的门店码', icon: 'none' })
  }
}

// 处理活动码（vc 为可选优惠券标识，透传到 surveyStore 供后续发券配置定位，本处不触发自动发券）
async function handleActivityCode(activityCode: string, vc?: string) {
  // 存入 surveyStore，触发 onShow 分流
  surveyStore.setActivityCode(activityCode)
  // 优惠券标识随活动码一起持久化（仅识别记录，发券仍由 admin 端手动触发）
  surveyStore.setPendingCouponVc(vc)

  // 未登录 → 跳登录页（登录后回首页，onShow 再分流）
  if (!isLoggedIn.value) {
    uni.navigateTo({ url: '/pages/login/login' })
    return
  }

  // 已登录 → 按真实会话状态分流（使用 navigateTo 保留首页在页面栈中，允许返回）。
  // setActivityCode 已保证同码保留会话/异码清空会话，store 即本活动权威状态；
  // 已提交场景据此零请求直达同意页/结果页——此前硬编码零值状态恒进签到页（计划 942720 断点①）
  const target = routeBySurveyState(surveyStore.routeState(true))
  if (target) {
    uni.navigateTo({ url: target })
  }
}

// 处理门店码
async function handleStoreQrCode(storeId: number) {
  try {
    const res = await fetchStore(storeId)
    if (res.store) {
      // 缓存归属门店
      uni.setStorageSync('homeStoreId', storeId)
      uni.setStorageSync('homeStore', res.store)
      homeStore.value = res.store

      // 记录到店（异步，不阻塞）
      try {
        await recordStoreVisit(storeId)
      } catch (err) {
        console.warn('记录到店失败:', err)
      }

      // 跳转核销码页
      uni.navigateTo({ url: '/pages/survey/verification' })
    }
  } catch {
    uni.showToast({ title: '门店信息获取失败', icon: 'none' })
  }
}

// 导航：核销码页（需登录）
function goVerifyCode() {
  if (!ensureLoggedIn()) return
  uni.navigateTo({ url: '/pages/survey/verification' })
}

// 导航：优惠券列表页（需登录）
function goCouponList() {
  if (!ensureLoggedIn()) return
  uni.navigateTo({ url: '/pages/coupon/coupon-list' })
}

// 导航：预约记录页（需登录）
function goAppointment() {
  if (!ensureLoggedIn()) return
  uni.navigateTo({ url: '/pages/followup/appointment' })
}

// 跳转报告详情（需登录）
function goReport(subjectId: number) {
  if (!ensureLoggedIn()) return
  uni.navigateTo({
    url: `/pages/records/report-detail?subjectId=${subjectId}`,
  })
}

// 跳转筛查地点（地图导航）
function goLocation(record: SubjectRecord) {
  // TODO: 从 record 取 screeningLocation（需扩展 SubjectRecord 类型）
  // 本期简化：跳转到活动地址（如有经纬度）
  uni.showToast({ title: '地点导航（待实现）', icon: 'none' })
}

// 跳转门店列表
function goStoreList() {
  uni.navigateTo({ url: '/pages/store/store-list' })
}

// 跳转门店详情
function goStoreDetail() {
  if (!homeStore.value) return
  uni.navigateTo({
    url: `/pages/store/store-detail?storeId=${homeStore.value.storeId}`,
  })
}

// 退出登录
function handleLogout() {
  uni.showModal({
    title: '提示',
    content: '确定要退出登录吗？',
    success: (res) => {
      if (res.confirm) {
        userStore.logout()
        surveyStore.reset()
        recordsStore.reset()
        // 清门店缓存
        uni.removeStorageSync('homeStoreId')
        uni.removeStorageSync('homeStore')
        uni.removeStorageSync('userLocation')
        uni.reLaunch({ url: '/pages/home/home' })
      }
    },
  })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.home-page {
  min-height: 100vh;
  background-color: #f9fafb;
}

/* --- 未登录提示条 --- */
.home-login-bar {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12rpx;
  padding: 24rpx 32rpx;
  margin: 32rpx 32rpx 0;
  background: linear-gradient(135deg, #fff7ed, #ffedd5);
  border-radius: 16rpx;
  border: 1rpx solid rgba(255, 107, 53, 0.2);
}

.home-login-bar__text {
  font-size: 28rpx;
  color: $orange-primary;
  font-weight: 500;
}

.home-login-bar__arrow {
  font-size: 32rpx;
  color: $orange-primary;
}

/* --- 已登录态 --- */
.home-banner {
  background-color: $orange-primary;
  padding: 32rpx 32rpx 48rpx;
  border-radius: 0 0 48rpx 48rpx;
}

.home-banner__inner {
  background-color: rgba(255, 255, 255, 0.1);
  border-radius: 32rpx;
  padding: 40rpx;
  position: relative;
  overflow: hidden;
  border: 1rpx solid rgba(255, 255, 255, 0.2);
  margin-top: 24rpx;
}

.home-banner__content {
  position: relative;
  z-index: 10;
}

.home-banner__title {
  display: block;
  color: #ffffff;
  font-size: 40rpx;
  font-weight: bold;
  margin-bottom: 8rpx;
}

.home-banner__desc {
  display: block;
  color: rgba(255, 255, 255, 0.9);
  font-size: 28rpx;
}

.home-banner__emoji {
  position: absolute;
  right: 32rpx;
  top: 50%;
  transform: translateY(-50%);
  font-size: 120rpx;
  opacity: 0.2;
}

.home-content {
  padding: 0 32rpx;
  margin-top: -32rpx;
}

.home-section {
  margin-bottom: 32rpx;
}

/* 扫码按钮区域增加顶部间距(与登录提示条分离) */
.home-section:first-child {
  margin-top: 24rpx;
}

/* 扫码按钮区域：两个并排按钮 */
.home-scan-btns {
  display: flex;
  gap: 20rpx;
}

.home-scan-inline-btn {
  flex: 1;
  padding: 28rpx 0;
  border-radius: 32rpx;
  font-size: 30rpx;
  font-weight: 500;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12rpx;
}

.home-scan-inline-btn::after {
  border: none;
}

.home-scan-inline-btn--activity {
  color: $orange-primary;
  background-color: #ffffff;
  border: 2rpx solid $orange-primary;
}

.home-scan-inline-btn--store {
  color: #2563eb;
  background-color: #ffffff;
  border: 2rpx solid #2563eb;
}

/* --- 功能入口卡片 --- */
.home-entries {
  display: flex;
  justify-content: space-between;
  gap: 20rpx;
}
.home-entry-card {
  flex: 1;
  background: #fff;
  border-radius: 20rpx;
  padding: 32rpx 16rpx;
  text-align: center;
  position: relative;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}
.home-entry-card__icon {
  display: block;
  font-size: 56rpx;
  margin-bottom: 12rpx;
}
.home-entry-card__title {
  display: block;
  font-size: 26rpx;
  color: #111827;
  font-weight: 500;
}
.home-entry-card__badge {
  position: absolute;
  top: 12rpx;
  right: 12rpx;
  background: #ef4444;
  color: #fff;
  font-size: 20rpx;
  padding: 4rpx 12rpx;
  border-radius: 16rpx;
  min-width: 32rpx;
  text-align: center;
}

.home-card {
  background-color: #ffffff;
  border-radius: 32rpx;
  padding: 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}

.home-card__header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 24rpx;
}

.home-card__title {
  font-size: 32rpx;
  font-weight: 500;
  color: #111827;
}

.home-card__link {
  font-size: 26rpx;
  color: $orange-primary;
}

/* --- 门店卡片 --- */
.home-store-card {
  display: flex;
  align-items: center;
  padding: 24rpx;
  background-color: #f9fafb;
  border-radius: 16rpx;
}

.home-store-card__main {
  flex: 1;
}

.home-store-card__name {
  display: block;
  font-size: 30rpx;
  font-weight: 500;
  color: #111827;
  margin-bottom: 8rpx;
}

.home-store-card__distance {
  display: block;
  font-size: 24rpx;
  color: #6b7280;
}

.home-store-card__arrow {
  font-size: 40rpx;
  color: #9ca3af;
}

.home-store-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 32rpx 0;
}

.home-store-empty__text {
  font-size: 28rpx;
  color: #6b7280;
  margin-bottom: 16rpx;
}

.home-store-empty__link {
  font-size: 26rpx;
  color: $orange-primary;
}

/* --- 记录列表 --- */
.home-loading,
.home-empty {
  padding: 48rpx 0;
  text-align: center;
}

.home-empty__text {
  font-size: 28rpx;
  color: #9ca3af;
}

.home-record-list {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}

.home-record-item {
  padding: 24rpx;
  background-color: #f9fafb;
  border-radius: 16rpx;
}

.home-record-item__main {
  margin-bottom: 16rpx;
}

.home-record-item__title {
  display: block;
  font-size: 30rpx;
  font-weight: 500;
  color: #111827;
  margin-bottom: 8rpx;
}

.home-record-item__date {
  display: block;
  font-size: 24rpx;
  color: #6b7280;
  margin-bottom: 12rpx;
}

.home-record-item__meta {
  display: flex;
  gap: 16rpx;
}

.home-record-item__status {
  font-size: 24rpx;
  padding: 4rpx 12rpx;
  border-radius: 8rpx;
}

.status-gray {
  background-color: #f3f4f6;
  color: #6b7280;
}

.status-blue {
  background-color: #dbeafe;
  color: #2563eb;
}

.status-green {
  background-color: #d1fae5;
  color: #059669;
}

.status-orange {
  background-color: #ffedd5;
  color: $orange-primary;
}

.home-record-item__level {
  font-size: 24rpx;
  color: #6b7280;
}

.home-record-item__actions {
  display: flex;
  gap: 24rpx;
}

.home-record-item__link {
  font-size: 26rpx;
  color: $orange-primary;
}

/* --- 占位 --- */
.home-placeholder {
  background-color: #f3f4f6;
  text-align: center;
  padding: 48rpx 32rpx;
}

.home-placeholder__text {
  font-size: 28rpx;
  color: #9ca3af;
}

/* --- 退出登录 --- */
.home-logout-btn {
  width: 100%;
  padding: 28rpx 0;
  border-radius: 32rpx;
  font-size: 30rpx;
  font-weight: 500;
  color: #ef4444;
  background-color: #ffffff;
  border: 1rpx solid #fecaca;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}

.home-logout-btn::after {
  border: none;
}
</style>
