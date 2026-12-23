<!-- src/frontend/app/src/pages/survey/survey.vue -->
<!-- CQUE-04/05 逐题作答页：一题一屏，快照驱动渲染，断点续答，提交按 nextRoute 分流 -->
<template>
  <view class="survey-page">
    <!-- 进度条（原型 survey.html）；加载失败时不渲染，避免出现「1/0」 -->
    <view class="progress" v-if="!loadError">
      <view class="progress__bar">
        <view class="progress__fill" :style="{ width: progressPercent + '%' }"></view>
      </view>
      <text class="progress__text">{{ currentIndex + 1 }}/{{ total }}</text>
    </view>

    <!-- 加载失败态：给出服务端文案与出口，避免停在 0 题空白屏 -->
    <view class="survey-error" v-if="loadError && !currentItem">
      <text class="survey-error__title">题目加载失败</text>
      <text class="survey-error__msg">{{ loadError }}</text>
      <button class="survey-error__btn" @tap="loadSnapshot">重试</button>
      <button class="survey-error__btn survey-error__btn--ghost" @tap="backToHome">返回首页重新扫码</button>
    </view>

    <!-- 当前题（题干/选项/必答全部来自快照，前端无硬编码） -->
    <view class="question" v-else-if="currentItem">
      <text class="question__num">问题 {{ currentIndex + 1 }}{{ currentItem.required ? ' *' : '' }}</text>
      <!-- 题干用 {{}} 文本插值直出（防 XSS，禁 v-html） -->
      <text class="question__title">{{ currentItem.title }}</text>
      <view class="question__body">
        <!-- 题型分发：mp-weixin 不支持 <component :is>，改用 v-if 链显式渲染（PRD §4.4） -->
        <!-- SINGLE 2 选项：是/否双大按钮 -->
        <QYesNo
          v-if="currentItem.questionType === 'SINGLE' && isYesNo"
          :item="currentItem"
          :modelValue="answers[currentItem.itemId]"
          @update:modelValue="onAnswer"
        />
        <!-- SINGLE 3+ / MULTIPLE：中性按钮（multi 区分单/多选） -->
        <QChoice
          v-else-if="currentItem.questionType === 'SINGLE' || currentItem.questionType === 'MULTIPLE'"
          :item="currentItem"
          :multi="currentItem.questionType === 'MULTIPLE'"
          :modelValue="answers[currentItem.itemId]"
          @update:modelValue="onAnswer"
        />
        <!-- TEXT / IMAGE(预留占位)：输入 -->
        <QText
          v-else-if="currentItem.questionType === 'TEXT' || currentItem.questionType === 'IMAGE'"
          :item="currentItem"
          :modelValue="answers[currentItem.itemId]"
          @update:modelValue="onAnswer"
        />
        <!-- COMPOSITE：config.fields[] 字段组合 -->
        <QComposite
          v-else-if="currentItem.questionType === 'COMPOSITE'"
          :item="currentItem"
          :modelValue="answers[currentItem.itemId]"
          @update:modelValue="onAnswer"
        />
      </view>
      <text class="question__hint">请填写或选择后点击"下一题"</text>
    </view>

    <!-- 底部导航（加载失败时隐藏，出口由错误态自带） -->
    <view class="survey-nav" v-if="!loadError">
      <button class="nav-btn nav-btn--prev" @tap="prev">{{ currentIndex === 0 ? '返回' : '上一题' }}</button>
      <button v-if="!isLast" class="nav-btn nav-btn--next" @tap="next">下一题</button>
      <button v-else class="nav-btn nav-btn--submit" :disabled="submitting" @tap="onSubmit">
        {{ submitting ? '提交中...' : '提交' }}
      </button>
    </view>

    <!-- 结果分析中遮罩（原型 loading-overlay） -->
    <view v-if="submitting" class="loading-overlay">
      <view class="loading-spinner"></view>
      <text class="loading-text">结果分析中...</text>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import { getQuestionnaire, submitAnswers, getResult } from '@/api/survey'
import { useSurveyStore } from '@/stores/survey'
import { parseItemOptions, parseItemConfig, encodeAnswer, genClientRequestId } from '@/utils/survey'
import { reLaunchWithRetry, ROUTE, resultRoute } from '@/utils/router'
import type { SurveyItem, SurveyQuestionnaireSnapshot, SurveyAnswer, SurveyResult } from '@/types/survey'
import QYesNo from '@/components/survey/QYesNo.vue'
import QChoice from '@/components/survey/QChoice.vue'
import QText from '@/components/survey/QText.vue'
import QComposite from '@/components/survey/QComposite.vue'

const surveyStore = useSurveyStore()
// 问卷快照
const snapshot = ref<SurveyQuestionnaireSnapshot | null>(null)
const items = ref<SurveyItem[]>([])
const currentIndex = ref(0)
// 原生作答 map：键=itemId，值=原生（未编码）
const answers = ref<Record<number, any>>({})
const submitting = ref(false)
// 题目加载失败文案（非空即渲染错误态；仅 console.error 会让页面停在 0 题空白屏）
const loadError = ref('')

const total = computed(() => items.value.length)
const currentItem = computed(() => items.value[currentIndex.value])
const isLast = computed(() => currentIndex.value === total.value - 1)
const progressPercent = computed(() => (total.value ? ((currentIndex.value + 1) / total.value) * 100 : 0))

// SINGLE 是否走是/否双按钮（恰好 2 选项）；其余 SINGLE 走中性单选按钮
const isYesNo = computed(() => {
  const it = currentItem.value
  // 非 SINGLE 不走 yesno
  if (!it || it.questionType !== 'SINGLE') return false
  return parseItemOptions(it).length === 2
})

onLoad(async () => {
  // 前置：须已签到（同意已延后到问卷后，此处不再检查 consented）
  if (!surveyStore.subjectId || !surveyStore.questionnaireId) {
    uni.reLaunch({ url: ROUTE.CHECKIN })
    return
  }
  // 已完成守卫（计划 942720 断点④）：服务端权威判定，防交叉设备/本地半失效漏网重答
  if (await redirectIfCompleted()) return
  await loadSnapshot()
})

// 服务端已提交守卫：getResult 无副作用，submitted=true → 落结果 + 清草稿 + 分流，返回 true 拦截作答。
// 正常链路（home/checkin 已分流）到此必为 false，仅一次串行 RTT 且发生在取题前，无闪屏；
// 查询失败 fail-open 放行——重复提交仍被服务端 409 + handleConflict 兜底链拦住
async function redirectIfCompleted(): Promise<boolean> {
  try {
    // getResult 成功裸 JSON 直返 SurveyResult（真实结果可安全入 store 缓存）
    const r = await getResult(surveyStore.subjectId)
    if (!r?.submitted) return false
    surveyStore.setResult(r)
    surveyStore.clearDraft()
    surveyStore.clearPendingClientRequestId()
    uni.showToast({ title: '您已完成本次筛查', icon: 'none' })
    // 欠同意先补同意页，已同意按计分去向分流（导航窗口内改道走重试收口防白屏）
    reLaunchWithRetry(surveyStore.consented ? resultRoute(r.nextRoute) : ROUTE.CONSENT)
    return true
  } catch (err) {
    console.error('[survey] redirectIfCompleted getResult failed', err)
    return false
  }
}

// 拉取脱敏快照 + 断点续答
async function loadSnapshot() {
  loadError.value = ''
  try {
    // getQuestionnaire 成功裸 JSON 直返 SurveyQuestionnaireSnapshot
    const snap = await getQuestionnaire(surveyStore.questionnaireId, surveyStore.subjectId)
    snapshot.value = snap
    // 缓存 structVersion（提交时原样回传，契约 §6 checklist）
    surveyStore.setSnapshot(snap.questionnaireId, snap.structVersion)
    items.value = snap.items
    // 断点续答：检测草稿（key 按 subjectId 键化）
    restoreDraft(snap.structVersion)
  } catch (err: any) {
    console.error('[survey] getQuestionnaire failed', err)
    // 优先展示服务端业务文案（如「本活动未配置问卷」），否则给通用兜底
    loadError.value = err?.message || '题目加载失败，请重试'
  }
}

// 错误态重新扫码：清会话回首页，避免带着失效的活动/受试者上下文原地重试
function backToHome() {
  surveyStore.reset()
  uni.reLaunch({ url: ROUTE.HOME })
}

// 草稿恢复：structVersion 一致 → 询问续答；不一致 → 废弃
function restoreDraft(ver: number) {
  const draft = surveyStore.loadDraft()
  // 无草稿直接返回
  if (!draft) return
  // 问卷已被编辑，草稿锚点失效 → 废弃
  if (draft.structVersion !== ver) {
    surveyStore.clearDraft()
    return
  }
  uni.showModal({
    title: '提示',
    content: '检测到上次未完成的作答，是否继续？',
    confirmText: '继续',
    cancelText: '重新开始',
    success: (r) => {
      if (r.confirm) {
        answers.value = draft.answers
        currentIndex.value = draft.currentIndex
      } else {
        // 用户选重新开始 → 清草稿
        surveyStore.clearDraft()
      }
    },
  })
}

// 作答变更（原生值 + 实时存草稿）
function onAnswer(nativeValue: any) {
  const itemId = currentItem.value!.itemId
  answers.value[itemId] = nativeValue
  // 实时存草稿（锚定 structVersion）
  surveyStore.saveDraft({
    structVersion: surveyStore.structVersion,
    currentIndex: currentIndex.value,
    answers: { ...answers.value },
  })
}

// 单题校验：返回错误文案 or null
function validateItem(item: SurveyItem): string | null {
  const val = answers.value[item.itemId]
  const cfg = parseItemConfig(item)
  // 非必答 → 跳过校验
  if (!item.required) return null
  // COMPOSITE 渲染即必填：所有字段非空（F8，本期无条件必填）
  if (item.questionType === 'COMPOSITE') {
    const map = (val || {}) as Record<string, string>
    const fields = cfg.fields || []
    for (const f of fields) {
      // 任一字段未填 → 报错
      if (!map[f.key]) return `请完成「${f.name}」`
    }
    return null
  }
  // MULTIPLE：数量校验
  if (item.questionType === 'MULTIPLE') {
    if (!Array.isArray(val) || val.length === 0) return '请选择一个选项'
    if (cfg.minSelect && val.length < cfg.minSelect) return `至少选择 ${cfg.minSelect} 项`
    if (cfg.maxSelect && val.length > cfg.maxSelect) return `最多选择 ${cfg.maxSelect} 项`
    return null
  }
  // TEXT：字数校验
  if (item.questionType === 'TEXT') {
    if (!val || !String(val).trim()) return '请填写此项'
    const len = String(val).trim().length
    if (cfg.minLen && len < cfg.minLen) return `至少 ${cfg.minLen} 字`
    if (cfg.maxLen && len > cfg.maxLen) return `最多 ${cfg.maxLen} 字`
    return null
  }
  // SINGLE：非空校验
  if (!val) return '请选择一个选项'
  return null
}

function prev() {
  // 首题返回 → 使用 navigateBack 自然回退到上一页（保留页面栈）
  if (currentIndex.value === 0) {
    uni.navigateBack()
    return
  }
  currentIndex.value--
}

function next() {
  // 切换前校验当前题
  const err = validateItem(currentItem.value!)
  if (err) {
    uni.showModal({ title: '提示', content: err, showCancel: false })
    return
  }
  if (!isLast.value) currentIndex.value++
}

// 提交（409 分流 + S7 UUID 复用重试 + S9 401 由 request.ts 处理）
async function onSubmit() {
  // 全量必答校验：逐题校验，首个失败题跳转 + 提示
  for (const item of items.value) {
    const err = validateItem(item)
    if (err) {
      currentIndex.value = items.value.indexOf(item)
      uni.showModal({ title: '提示', content: `第 ${currentIndex.value + 1} 题：${err}`, showCancel: false })
      return
    }
  }
  submitting.value = true
  try {
    // S7：提交会话 UUID —— 空/新会话则生成，重试/重提复用同一 UUID（命中服务端 dedup）
    if (!surveyStore.pendingClientRequestId) {
      surveyStore.setPendingClientRequestId(genClientRequestId())
    }
    const payloadAnswers = buildEncodedAnswers()
    const result = await submitWithRetry(payloadAnswers)
    // 成功：缓存结果 + 清草稿 + 清 pending UUID（setResult 内部设置 submitted=true）
    surveyStore.setResult(result)
    surveyStore.clearDraft()
    surveyStore.clearPendingClientRequestId()
    // 提交后先走知情同意（延迟到问卷后），已同意则直接进结果页
    if (!surveyStore.consented) {
      uni.reLaunch({ url: ROUTE.CONSENT })
    } else {
      uni.reLaunch({ url: resultRoute(result.nextRoute) })
    }
  } catch (err) {
    // 统一异常分流（409 重复 / 409 structVersion / 其它）
    await handleSubmitError(err)
  } finally {
    submitting.value = false
  }
}

// 编码全部作答（契约 §3.3：value = JSON.stringify(原生)）
function buildEncodedAnswers(): SurveyAnswer[] {
  return items.value.map((it) => ({
    itemId: it.itemId,
    problemId: it.problemId,
    value: encodeAnswer(it.questionType, answers.value[it.itemId]),
  }))
}

// S7：网络超时/5xx 自动重试（复用同一 pendingClientRequestId），最多 2 次，间隔 1s
async function submitWithRetry(payloadAnswers: SurveyAnswer[]): Promise<SurveyResult> {
  const MAX_RETRY = 2
  let lastErr: any = null
  for (let attempt = 0; attempt <= MAX_RETRY; attempt++) {
    try {
      // submitAnswers 成功裸 JSON 直返 SurveyResult；复用会话 UUID（重试不换，命中 dedup）
      const res = await submitAnswers(
        surveyStore.questionnaireId,
        { subjectId: surveyStore.subjectId, structVersion: surveyStore.structVersion, answers: payloadAnswers },
        surveyStore.pendingClientRequestId,
      )
      return res
    } catch (err: any) {
      lastErr = err
      // 仅对「网络失败/5xx」重试；4xx 业务错误（含 409）直接抛出交 handleSubmitError
      if (isRetryable(err)) {
        await delay(1000)
        continue
      }
      throw err
    }
  }
  throw lastErr
}

// 判定是否可重试：网络失败（uni.request fail，无 code/reason）或 HTTP 5xx
function isRetryable(err: any): boolean {
  // uni.request fail 对象：有 errMsg，无 code/reason
  if (err && err.errMsg && !err.code && !err.reason) return true
  // Kratos 5xx：code >= 500
  if (err && typeof err.code === 'number' && err.code >= 500) return true
  return false
}

// 延时工具（重试间隔）
function delay(ms: number) {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

// 提交异常分流
async function handleSubmitError(err: any) {
  const code = err?.code
  // 409：重复答卷 or structVersion 不一致（用 getResult 鲁棒判别，不靠 message 文本）
  if (code === 409) {
    await handleConflict()
    return
  }
  // 400/403/412/429 等：request.ts 已 toast message；清 pending UUID（下次提交=新会话新 UUID）
  // 401 由 request.ts 自动刷新处理（S9），不会到这里
  surveyStore.clearPendingClientRequestId()
  console.error('[survey] submit error', err)
}

// 409 分流：getResult 判别重复 vs structVersion
async function handleConflict() {
  try {
    // getResult 成功裸 JSON 直返 SurveyResult
    const r = await getResult(surveyStore.subjectId)
    if (r.submitted) {
      // 重复答卷：跳结果页（不重答，RR-F08）
      surveyStore.setResult(r)
      surveyStore.clearDraft()
      surveyStore.clearPendingClientRequestId()
      const url = resultRoute(r.nextRoute)
      uni.showToast({ title: '您已完成本次筛查', icon: 'none' })
      setTimeout(() => uni.reLaunch({ url }), 1200)
    } else {
      // structVersion 不一致：清草稿 + 重拉快照（新 structVersion）+ 提示重新检查（RR-F07）
      surveyStore.clearDraft()
      surveyStore.clearPendingClientRequestId()
      uni.showModal({ title: '提示', content: '问卷已更新，请检查作答后重新提交', showCancel: false })
      await loadSnapshot()
    }
  } catch (e) {
    console.error('[survey] handleConflict getResult failed', e)
    surveyStore.clearPendingClientRequestId()
  }
}
</script>

<style scoped lang="scss">
@import '@/styles/survey.scss';

.survey-page {
  min-height: 100vh;
  background: #fff;
  display: flex;
  flex-direction: column;
}
/* 题目加载失败态（替代此前的 0 题空白屏） */
.survey-error {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 64rpx 48rpx;
}
.survey-error__title {
  font-size: 34rpx;
  font-weight: 600;
  color: #333;
  margin-bottom: 16rpx;
}
.survey-error__msg {
  font-size: 28rpx;
  color: #888;
  text-align: center;
  line-height: 1.6;
  margin-bottom: 48rpx;
}
.survey-error__btn {
  width: 100%;
  max-width: 480rpx;
  margin-bottom: 24rpx;
  background: #ff6b35;
  color: #fff;
  border-radius: 44rpx;
  font-size: 30rpx;
}
.survey-error__btn--ghost {
  background: #fff;
  color: #ff6b35;
  border: 2rpx solid #ff6b35;
}
.progress {
  display: flex;
  align-items: center;
  padding: 24rpx 32rpx;
}
.progress__bar {
  flex: 1;
  height: 12rpx;
  background: #f3f4f6;
  border-radius: 6rpx;
  overflow: hidden;
  margin-right: 24rpx;
}
.progress__fill {
  height: 100%;
  background: $orange-primary;
  transition: width 0.3s;
}
.progress__text {
  font-size: 26rpx;
  color: #6b7280;
}
.question {
  flex: 1;
  padding: 32rpx;
}
.question__num {
  display: block;
  font-size: 32rpx;
  font-weight: bold;
  color: $orange-primary;
  margin-bottom: 16rpx;
}
.question__title {
  display: block;
  font-size: 44rpx;
  font-weight: bold;
  color: #111827;
  line-height: 1.4;
  margin-bottom: 48rpx;
}
.question__body {
  margin-bottom: 32rpx;
}
.question__hint {
  display: block;
  font-size: 26rpx;
  color: #9ca3af;
}
.survey-nav {
  display: flex;
  gap: 24rpx;
  padding: 24rpx 32rpx;
  border-top: 1rpx solid #f3f4f6;
}
.nav-btn {
  flex: 1;
  padding: 28rpx 0;
  border-radius: 24rpx;
  font-size: 32rpx;
}
.nav-btn::after {
  border: none;
}
.nav-btn--prev {
  background: $orange-50;
  color: $orange-primary;
}
.nav-btn--next {
  @include orange-primary-btn;
  color: #fff;
}
.nav-btn--submit {
  @include orange-primary-btn;
  color: #fff;
}
.nav-btn--submit[disabled] {
  @include disabled-btn;
}

/* 结果分析中遮罩 */
.loading-overlay {
  position: fixed;
  inset: 0;
  background: rgba(255, 255, 255, 0.9);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  z-index: 999;
}
.loading-spinner {
  width: 80rpx;
  height: 80rpx;
  border: 8rpx solid #f3f4f6;
  border-top-color: $orange-primary;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}
.loading-text {
  margin-top: 32rpx;
  font-size: 30rpx;
  color: #6b7280;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
