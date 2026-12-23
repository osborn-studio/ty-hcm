<template>
  <view class="report-page">
    <!-- 加载中 -->
    <view v-if="loading" class="report-loading">
      <text>加载中...</text>
    </view>

    <!-- 错误态 -->
    <view v-else-if="errorText" class="report-error">
      <text class="report-error__text">{{ errorText }}</text>
      <button class="report-error__btn" @tap="goBack">返回</button>
    </view>

    <!-- 报告内容 -->
    <view v-else-if="report" class="report-content">
      <!-- 筛查结果卡片 -->
      <view class="report-card report-result-card">
        <view class="report-result-card__icon">
          <text class="report-result-card__emoji">✓</text>
        </view>
        <text class="report-result-card__title">{{ report.levelName || '筛查完成' }}</text>
        <text class="report-result-card__score">总分：{{ report.totalScore }}</text>
      </view>

      <!-- 听力图 -->
      <view v-if="hasAudiogram" class="report-card">
        <text class="report-card__title">听力图</text>
        <AudiogramChart :curves="report.audiogramCurves!" />

        <!-- 各频率阈值数字列表（可折叠） -->
        <view class="threshold-section">
          <view class="threshold-header" @tap="thresholdExpanded = !thresholdExpanded">
            <text class="threshold-title">各频率阈值详情</text>
            <text class="threshold-toggle">{{ thresholdExpanded ? '收起' : '展开' }}</text>
          </view>
          <view v-if="thresholdExpanded" class="threshold-table">
            <view class="threshold-row threshold-header-row">
              <text class="threshold-cell">频率(Hz)</text>
              <text class="threshold-cell threshold-left">左耳(dB)</text>
              <text class="threshold-cell threshold-right">右耳(dB)</text>
            </view>
            <view v-for="freq in thresholdFrequencies" :key="freq" class="threshold-row">
              <text class="threshold-cell">{{ freq }}</text>
              <text class="threshold-cell threshold-left">{{ getThreshold('left', freq) }}</text>
              <text class="threshold-cell threshold-right">{{ getThreshold('right', freq) }}</text>
            </view>
          </view>
        </view>
      </view>
      <view
        v-else-if="report.journeyStatus === 'TESTED' || report.journeyStatus === 'REPORTED'"
        class="report-card"
      >
        <view class="report-audiogram-empty">
          <text class="report-audiogram-empty__text">听力检测数据待生成</text>
        </view>
      </view>

      <!-- 听力损失分级（WHO 1997，基于 PTA） -->
      <view v-if="report.hearingLossGrade?.hasData" class="report-card">
        <text class="report-card__title">听力损失分级</text>
        <view class="grade-overall">
          <text class="grade-overall__label">综合评估</text>
          <text
            class="grade-overall__value"
            :class="gradeColorClass(report.hearingLossGrade.overallWhoGrade)"
          >
            {{ report.hearingLossGrade.overallGradeName }}
          </text>
        </view>
        <view class="grade-per-ear">
          <view class="grade-ear">
            <text class="grade-ear__side grade-ear__side--left">左耳</text>
            <text class="grade-ear__name">{{ report.hearingLossGrade.leftGradeName }}</text>
            <text class="grade-ear__pta">PTA：{{ report.hearingLossGrade.leftPtaDb }} dB</text>
          </view>
          <view class="grade-ear">
            <text class="grade-ear__side grade-ear__side--right">右耳</text>
            <text class="grade-ear__name">{{ report.hearingLossGrade.rightGradeName }}</text>
            <text class="grade-ear__pta">PTA：{{ report.hearingLossGrade.rightPtaDb }} dB</text>
          </view>
        </view>
        <view class="grade-scale">
          <text class="grade-scale__title">WHO 分级参考</text>
          <text class="grade-scale__row">正常 ≤25 dB · 轻度 26-40 · 中度 41-55</text>
          <text class="grade-scale__row">中重度 56-70 · 重度 71-90 · 极重度 &gt;90</text>
        </view>
      </view>

      <!-- OAE 摘要（耳声发射通过/未通过） -->
      <view v-if="report.oaeSummary?.hasData" class="report-card">
        <text class="report-card__title">耳声发射（OAE）</text>
        <view class="oae-row">
          <text class="oae-label">DP-Gram</text>
          <text class="oae-pass">通过 {{ report.oaeSummary.dpGramPassCount }}</text>
          <text class="oae-fail">未通过 {{ report.oaeSummary.dpGramFailCount }}</text>
        </view>
        <view class="oae-row">
          <text class="oae-label">TEOAE 频带</text>
          <text class="oae-pass">接受 {{ report.oaeSummary.teOaeAcceptedCount }}</text>
          <text class="oae-fail">拒绝 {{ report.oaeSummary.teOaeRejectedCount }}</text>
        </view>
        <text class="oae-note">说明：OAE 用于反映耳蜗外毛细胞功能，常用于新生儿及婴幼儿听力筛查。</text>
      </view>

      <!-- 健康建议 -->
      <view class="report-card">
        <text class="report-card__title">健康建议</text>
        <text class="report-advice">{{ report.advice || '暂无建议' }}</text>
      </view>

      <!-- 筛查信息 -->
      <view class="report-card">
        <text class="report-card__title">筛查信息</text>
        <view class="report-info-row">
          <text class="report-info-row__label">活动</text>
          <text class="report-info-row__value">{{ report.activityName || '未知活动' }}</text>
        </view>
        <view class="report-info-row">
          <text class="report-info-row__label">日期</text>
          <text class="report-info-row__value">{{ formatDate(report.activityStartDate) }}</text>
        </view>
        <view class="report-info-row">
          <text class="report-info-row__label">地点</text>
          <text class="report-info-row__value">{{ report.activityPlaceName || '—' }}</text>
        </view>
        <view class="report-info-row">
          <text class="report-info-row__label">编号</text>
          <text class="report-info-row__value">{{ report.subjectNo }}</text>
        </view>
      </view>

      <!-- 问卷作答详情（折叠） -->
      <view class="report-card">
        <view class="report-card__header" @tap="answersExpanded = !answersExpanded">
          <text class="report-card__title">问卷作答详情</text>
          <text class="report-card__toggle">{{ answersExpanded ? '收起' : '展开' }}</text>
        </view>
        <view v-if="answersExpanded" class="report-answers">
          <view
            v-for="answer in report.answers"
            :key="answer.itemId"
            class="report-answer-item"
          >
            <text class="report-answer-item__title">
              {{ answer.sortOrder }}. {{ answer.title }}
            </text>
            <text class="report-answer-item__value">{{ formatAnswerValue(answer) }}</text>
          </view>
        </view>
      </view>

      <!-- 筛查地点（anchor 锚点） -->
      <view id="screeningLocation" class="report-card">
        <text class="report-card__title">筛查地点</text>
        <view v-if="report.screeningLocation?.placeName" class="report-location">
          <text class="report-location__name">{{ report.screeningLocation.placeName }}</text>
          <text class="report-location__address">{{ report.screeningLocation.address }}</text>
          <view
            v-if="report.screeningLocation.latitude && report.screeningLocation.longitude"
            class="report-location__nav"
            @tap="openMapNav"
          >
            <text>导航到此处 ›</text>
          </view>
        </view>
        <view v-else class="report-location-empty">
          <text>暂无地点信息</text>
        </view>
      </view>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, nextTick, computed } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import { fetchReport } from '@/api/subjects'
import type { GetReportResponse, ReportAnswer } from '@/types/subjects'
import AudiogramChart from '@/components/chart/AudiogramChart.vue'

const loading = ref(false)
const errorText = ref('')
const report = ref<GetReportResponse | null>(null)
const answersExpanded = ref(false)

// 是否有听力图数据
const hasAudiogram = computed(() => {
  return report.value?.audiogramCurves && report.value.audiogramCurves.length > 0
})

// 阈值数字列表
const thresholdExpanded = ref(false)
const thresholdFrequencies = [250, 500, 1000, 2000, 3000, 4000, 6000, 8000]

// 获取指定侧别和频率的阈值
function getThreshold(side: 'left' | 'right', freq: number): string {
  if (!report.value?.audiogramCurves) return '-'

  const curve = report.value.audiogramCurves.find(
    (c) => c.side === side && c.conduction === 'air',
  )
  if (!curve) return '-'

  const point = curve.points.find((p) => p.freqHz === freq)
  return point ? String(point.thresholdDb) : '-'
}

// WHO 等级对应的颜色 class（0=正常，1=轻度，...，5=极重度）
function gradeColorClass(grade: number): string {
  switch (grade) {
    case 0:
      return 'grade-green'
    case 1:
      return 'grade-yellow'
    case 2:
      return 'grade-orange'
    case 3:
    case 4:
      return 'grade-red'
    case 5:
      return 'grade-darkred'
    default:
      return 'grade-gray'
  }
}

onLoad(async (options) => {
  const subjectId = Number(options?.subjectId)
  if (!subjectId) {
    uni.showToast({ title: '参数错误', icon: 'none' })
    return
  }

  loading.value = true
  errorText.value = ''
  try {
    report.value = await fetchReport(subjectId)
    // 如果有 anchor 参数，延迟滚动到筛查地点区域
    if (options?.anchor === 'screeningLocation') {
      nextTick(() => {
        uni.pageScrollTo({ selector: '#screeningLocation', duration: 300 })
      })
    }
  } catch (err: any) {
    console.error('[ReportDetail] fetch failed:', err)
    if (err?.code === 403) {
      errorText.value = '无权查看此报告'
    } else if (err?.code === 404) {
      errorText.value = '未找到报告'
    } else {
      uni.showToast({ title: '加载失败', icon: 'none' })
    }
  } finally {
    loading.value = false
  }
})

function formatDate(dateStr: string): string {
  if (!dateStr) return '—'
  try {
    const date = new Date(dateStr)
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
  } catch {
    return '—'
  }
}

function formatAnswerValue(answer: ReportAnswer): string {
  // 优先使用后端映射好的展示文案（选择题已把选项值翻译为选项文案）
  if (answer.valueDisplay) return answer.valueDisplay
  try {
    const val = JSON.parse(answer.value)
    if (answer.questionType === 'MULTIPLE' && Array.isArray(val)) {
      return val.join('，')
    }
    return String(val)
  } catch {
    return answer.value || '—'
  }
}

function openMapNav() {
  if (!report.value?.screeningLocation?.latitude || !report.value?.screeningLocation?.longitude) {
    return
  }
  uni.openLocation({
    latitude: report.value.screeningLocation.latitude,
    longitude: report.value.screeningLocation.longitude,
    name: report.value.screeningLocation.placeName,
    address: report.value.screeningLocation.address,
    fail: () => {
      uni.showToast({ title: '导航功能不可用', icon: 'none' })
    },
  })
}

function goBack() {
  uni.navigateBack()
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.report-page {
  min-height: 100vh;
  background-color: #f9fafb;
  padding: 32rpx;
}

.report-loading,
.report-error {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 60vh;
}

.report-error__text {
  font-size: 30rpx;
  color: #6b7280;
  margin-bottom: 32rpx;
}

.report-error__btn {
  padding: 20rpx 48rpx;
  border-radius: 16rpx;
  font-size: 28rpx;
  color: #ffffff;
  background-color: $orange-primary;
  border: none;
}

.report-error__btn::after {
  border: none;
}

.report-content {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}

.report-card {
  background-color: #ffffff;
  border-radius: 24rpx;
  padding: 32rpx;
  box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.05);
}

.report-card__title {
  display: block;
  font-size: 32rpx;
  font-weight: 500;
  color: #111827;
  margin-bottom: 20rpx;
}

.report-card__header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 20rpx;
}

.report-card__toggle {
  font-size: 26rpx;
  color: $orange-primary;
}

/* --- 结果卡片 --- */
.report-result-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 48rpx 32rpx;
}

.report-result-card__icon {
  width: 128rpx;
  height: 128rpx;
  border-radius: 50%;
  background-color: #d1fae5;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 24rpx;
}

.report-result-card__emoji {
  font-size: 64rpx;
  color: #059669;
}

.report-result-card__title {
  font-size: 36rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 12rpx;
}

.report-result-card__score {
  font-size: 28rpx;
  color: #6b7280;
}

/* --- 健康建议 --- */
.report-advice {
  display: block;
  font-size: 28rpx;
  color: #374151;
  line-height: 1.6;
}

/* --- 信息行 --- */
.report-info-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 16rpx 0;
  border-bottom: 1rpx solid #f3f4f6;
}

.report-info-row:last-child {
  border-bottom: none;
}

.report-info-row__label {
  font-size: 28rpx;
  color: #6b7280;
}

.report-info-row__value {
  font-size: 28rpx;
  color: #111827;
  font-weight: 500;
}

/* --- 作答详情 --- */
.report-answers {
  display: flex;
  flex-direction: column;
  gap: 24rpx;
}

.report-answer-item {
  padding: 16rpx 0;
  border-bottom: 1rpx solid #f3f4f6;
}

.report-answer-item:last-child {
  border-bottom: none;
}

.report-answer-item__title {
  display: block;
  font-size: 28rpx;
  color: #374151;
  margin-bottom: 8rpx;
}

.report-answer-item__value {
  display: block;
  font-size: 28rpx;
  color: $orange-primary;
  font-weight: 500;
}

/* --- 筛查地点 --- */
.report-location {
  display: flex;
  flex-direction: column;
  gap: 12rpx;
}

.report-location__name {
  font-size: 30rpx;
  font-weight: 500;
  color: #111827;
}

.report-location__address {
  font-size: 26rpx;
  color: #6b7280;
}

.report-location__nav {
  display: inline-block;
  margin-top: 16rpx;
  padding: 16rpx 24rpx;
  background-color: #fff7ed;
  border-radius: 12rpx;
  font-size: 26rpx;
  color: $orange-primary;
}

.report-location-empty {
  text-align: center;
  padding: 32rpx 0;
  font-size: 28rpx;
  color: #9ca3af;
}

/* --- 听力图空态 --- */
.report-audiogram-empty {
  text-align: center;
  padding: 48rpx 0;
}

.report-audiogram-empty__text {
  font-size: 28rpx;
  color: #9ca3af;
}

/* --- 阈值数字列表 --- */
.threshold-section {
  margin-top: 24rpx;
  border-top: 1rpx solid #f3f4f6;
  padding-top: 24rpx;
}

.threshold-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 16rpx 0;
}

.threshold-title {
  font-size: 28rpx;
  font-weight: 500;
  color: #374151;
}

.threshold-toggle {
  font-size: 26rpx;
  color: $orange-primary;
}

.threshold-table {
  margin-top: 16rpx;
  border: 1rpx solid #e5e7eb;
  border-radius: 12rpx;
  overflow: hidden;
}

.threshold-row {
  display: flex;
  border-bottom: 1rpx solid #e5e7eb;
}

.threshold-row:last-child {
  border-bottom: none;
}

.threshold-header-row {
  background-color: #f9fafb;
  font-weight: 500;
}

.threshold-cell {
  flex: 1;
  padding: 20rpx;
  font-size: 26rpx;
  color: #374151;
  text-align: center;
}

.threshold-left {
  color: #1E88E5;
  font-weight: 500;
}

.threshold-right {
  color: #E53935;
  font-weight: 500;
}

/* --- 听力损失分级卡片 --- */
.grade-overall {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 24rpx;
  background-color: #f9fafb;
  border-radius: 16rpx;
  margin-bottom: 20rpx;
}

.grade-overall__label {
  font-size: 28rpx;
  color: #6b7280;
}

.grade-overall__value {
  font-size: 36rpx;
  font-weight: bold;
}

.grade-per-ear {
  display: flex;
  gap: 16rpx;
  margin-bottom: 20rpx;
}

.grade-ear {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 20rpx;
  background-color: #f9fafb;
  border-radius: 12rpx;
  gap: 8rpx;
}

.grade-ear__side {
  font-size: 26rpx;
  font-weight: 500;
  padding: 4rpx 16rpx;
  border-radius: 8rpx;
  color: #ffffff;
}

.grade-ear__side--left {
  background-color: #1E88E5;
}

.grade-ear__side--right {
  background-color: #E53935;
}

.grade-ear__name {
  font-size: 30rpx;
  font-weight: 500;
  color: #111827;
}

.grade-ear__pta {
  font-size: 24rpx;
  color: #6b7280;
}

.grade-scale {
  padding: 16rpx 20rpx;
  background-color: #fffbeb;
  border-radius: 12rpx;
  border: 1rpx solid #fde68a;
}

.grade-scale__title {
  display: block;
  font-size: 24rpx;
  font-weight: 500;
  color: #92400e;
  margin-bottom: 8rpx;
}

.grade-scale__row {
  display: block;
  font-size: 22rpx;
  color: #78350f;
  line-height: 1.6;
}

.grade-green {
  color: #059669;
}

.grade-yellow {
  color: #d97706;
}

.grade-orange {
  color: #ea580c;
}

.grade-red {
  color: #dc2626;
}

.grade-darkred {
  color: #991b1b;
}

.grade-gray {
  color: #6b7280;
}

/* --- OAE 摘要卡片 --- */
.oae-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 16rpx 0;
  border-bottom: 1rpx solid #f3f4f6;
}

.oae-row:last-of-type {
  border-bottom: none;
}

.oae-label {
  font-size: 28rpx;
  font-weight: 500;
  color: #374151;
}

.oae-pass {
  font-size: 26rpx;
  color: #059669;
  background-color: #d1fae5;
  padding: 6rpx 16rpx;
  border-radius: 8rpx;
}

.oae-fail {
  font-size: 26rpx;
  color: #dc2626;
  background-color: #fee2e2;
  padding: 6rpx 16rpx;
  border-radius: 8rpx;
}

.oae-note {
  display: block;
  margin-top: 16rpx;
  padding: 16rpx 20rpx;
  background-color: #eff6ff;
  border-radius: 12rpx;
  font-size: 24rpx;
  color: #1e40af;
  line-height: 1.5;
}
</style>
