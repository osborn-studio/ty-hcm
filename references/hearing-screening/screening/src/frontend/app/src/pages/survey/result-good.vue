<!-- src/frontend/app/src/pages/survey/result-good.vue -->
<!-- CQUE-07 良好结果页（nextRoute=good）。levelName/advice 来自服务端，禁硬编码 -->
<template>
  <view class="result-page">
    <view class="result-success"><text class="result-success__mark">✓</text></view>
    <!-- 评估结论来自服务端 levelName（无则兜底文案） -->
    <text class="result-title">{{ levelName || '听力状况良好' }}</text>
    <text class="result-subtitle">感谢您参与本次社区听力健康筛查！</text>

    <view class="result-card">
      <text class="result-card__h">筛查摘要</text>
      <text class="result-card__conclusion">评估结论：{{ levelName || '您的自我评估情况良好' }}</text>
    </view>

    <view class="result-tip">
      <text class="result-tip__h">温馨提醒</text>
      <!-- 建议文案来自服务端 advice（无则兜底） -->
      <text class="result-tip__advice">{{ advice || '建议继续保持良好的用耳习惯，每年定期复查听力。' }}</text>
    </view>

    <button class="result-btn" @tap="finish">完成</button>
    <text class="result-disclaimer">本筛查仅供参考，不作为临床诊断依据</text>
  </view>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import { useSurveyStore } from '@/stores/survey'
import { getResult } from '@/api/survey'
import { ROUTE } from '@/utils/router'

const surveyStore = useSurveyStore()
// 等级名称/建议（来自服务端 SurveyResult）
const levelName = ref('')
const advice = ref('')

onLoad(async () => {
  // 优先用 submit 缓存（survey.vue 提交后 setResult 填充）
  if (surveyStore.result?.submitted) {
    levelName.value = surveyStore.result.levelName
    advice.value = surveyStore.result.advice
    return
  }
  // 冷启动进入（无 result 缓存但有 subjectId）→ 查历史结果（S3 重复进入）
  if (surveyStore.subjectId) {
    try {
      // getResult 成功裸 JSON 直返 SurveyResult
      const r = await getResult(surveyStore.subjectId)
      if (r.submitted) {
        surveyStore.setResult(r)
        levelName.value = r.levelName
        advice.value = r.advice
      }
    } catch (err) {
      console.error('[result-good] getResult failed', err)
    }
  }
})

function finish() {
  // 完成回首页（home 不对 submitted 态自动跳结果页，避免困在结果页；结果可经首页按钮重看）
  uni.reLaunch({ url: ROUTE.HOME })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.result-page {
  min-height: 100vh;
  background: #fff;
  padding: 80rpx 48rpx;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.result-success {
  width: 128rpx;
  height: 128rpx;
  border-radius: 50%;
  background: #ecfdf5;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 32rpx;
}
.result-success__mark {
  font-size: 72rpx;
  color: #16a34a;
  font-weight: bold;
}
.result-title {
  font-size: 48rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 16rpx;
}
.result-subtitle {
  font-size: 28rpx;
  color: #6b7280;
  margin-bottom: 48rpx;
}
.result-card {
  width: 100%;
  background: #fff;
  border-radius: 24rpx;
  padding: 40rpx;
  box-shadow: 0 2rpx 12rpx rgba(0, 0, 0, 0.06);
  margin-bottom: 24rpx;
}
.result-card__h {
  display: block;
  font-size: 32rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 16rpx;
}
.result-card__conclusion {
  display: block;
  font-size: 28rpx;
  color: #16a34a;
}
.result-tip {
  width: 100%;
  background: #eff6ff;
  border-left: 8rpx solid #3b82f6;
  border-radius: 16rpx;
  padding: 32rpx;
  margin-bottom: 48rpx;
}
.result-tip__h {
  display: block;
  font-size: 28rpx;
  font-weight: bold;
  color: #1d4ed8;
  margin-bottom: 12rpx;
}
.result-tip__advice {
  display: block;
  font-size: 26rpx;
  color: #1e40af;
  line-height: 1.7;
}
.result-btn {
  background: $orange-primary;
  color: #fff;
  width: 100%;
  padding: 32rpx 0;
  border-radius: 24rpx;
  font-size: 34rpx;
  font-weight: bold;
}
.result-btn::after {
  border: none;
}
.result-disclaimer {
  font-size: 22rpx;
  color: #9ca3af;
  margin-top: 24rpx;
}
</style>
