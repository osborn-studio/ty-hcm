<template>
  <view class="policy-page">
    <view class="policy-nav">
      <text class="policy-nav__close" @tap="back">✕</text>
      <text class="policy-nav__title">用户协议与隐私政策</text>
    </view>
    <scroll-view class="policy-body" scroll-y>
      <text class="policy-h">1. 导言</text>
      <text class="policy-p">欢迎参加本次社区听力健康筛查活动。本协议旨在向您说明我们如何收集、使用和保护您的个人信息。参与本次活动即表示您已阅读并同意本协议的所有条款。</text>
      <text class="policy-h">2. 信息收集与使用</text>
      <text class="policy-p">在筛查过程中，我们将收集您的以下信息：</text>
      <text class="policy-li">• 受试者唯一标识（由系统自动生成）；</text>
      <text class="policy-li">• 听力筛查问卷的回答结果；</text>
      <text class="policy-li">• 在后续专业检查中产生的听力学检测数据。</text>
      <text class="policy-p">以上信息将仅用于：(1) 生成您的个人听力健康报告；(2) 社区公益活动的统计与分析；(3) 工作人员根据结果向您提供必要的健康回访及咨询建议。</text>
      <text class="policy-h">3. 隐私保护</text>
      <text class="policy-p">我们承诺对您的个人信息严格保密。除非法律法规另有规定或征得您的明确同意，我们不会向任何第三方机构或个人提供您的隐私数据。所有数据均存储在受保护的云端服务器中。</text>
      <text class="policy-h">4. 用户权利</text>
      <text class="policy-p">您有权随时了解您的筛查进度和结果，并有权要求我们删除您的个人档案信息。如果您对本次活动有任何疑问，请联系现场工作人员。</text>
      <!-- 版本号（本期补，契约 §4.3 policyVersion） -->
      <text class="policy-version">版本号：{{ POLICY_VERSION }}</text>
    </scroll-view>
    <view class="policy-footer">
      <button class="policy-btn" @tap="back">我已阅读</button>
    </view>
  </view>
</template>

<script setup lang="ts">
import { POLICY_VERSION } from '@/utils/survey'

// 关闭/已阅读均返回上一页（consent）
function back() {
  uni.navigateBack({ delta: 1 })
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.policy-page {
  min-height: 100vh;
  background: #fff;
  display: flex;
  flex-direction: column;
}
.policy-nav {
  display: flex;
  align-items: center;
  padding: 24rpx 32rpx;
  border-bottom: 1rpx solid #f3f4f6;
}
.policy-nav__close {
  font-size: 40rpx;
  color: #6b7280;
  padding-right: 24rpx;
}
.policy-nav__title {
  font-size: 32rpx;
  font-weight: bold;
  color: #111827;
}
.policy-body {
  flex: 1;
  padding: 32rpx;
  line-height: 1.8;
}
.policy-h {
  display: block;
  font-size: 32rpx;
  font-weight: bold;
  color: #1f2937;
  margin: 32rpx 0 16rpx;
}
.policy-p {
  display: block;
  font-size: 28rpx;
  color: #4b5563;
  margin-bottom: 12rpx;
}
.policy-li {
  display: block;
  font-size: 28rpx;
  color: #4b5563;
  margin-bottom: 8rpx;
  padding-left: 16rpx;
}
.policy-version {
  display: block;
  font-size: 24rpx;
  color: #9ca3af;
  margin-top: 48rpx;
}
.policy-footer {
  padding: 32rpx;
  border-top: 1rpx solid #f3f4f6;
}
.policy-btn {
  @include orange-primary-btn;
  width: 100%;
  padding: 28rpx 0;
  font-size: 32rpx;
}
.policy-btn::after {
  border: none;
}
</style>
