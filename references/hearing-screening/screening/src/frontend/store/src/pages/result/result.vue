<template>
	<view class="result-page">
		<PageHeader title="测试结果" variant="light" />

		<scroll-view scroll-y class="result-content">
			<!-- 内部包裹层：scroll-view 的 padding/margin 右侧会失效，用普通 view 承载留白 -->
			<view class="result-content__inner">
				<!-- 基础信息 -->
				<view class="card">
				<view class="card__title">
					<view class="card__title-icon">👤</view>
					<view class="card__title-text">基础信息</view>
				</view>
				<view class="card__list">
					<view class="card__row">
						<view class="card__label">受试者编号</view>
						<view class="card__value">{{ result.subject?.subjectNo || '--' }}</view>
					</view>
					<!-- 姓名/联系方式：有值才展示，无值隐藏该行 -->
					<view v-if="result.subject?.name" class="card__row">
						<view class="card__label">姓名</view>
						<view class="card__value">{{ result.subject.name }}</view>
					</view>
					<view v-if="result.subject?.phone" class="card__row">
						<view class="card__label">联系方式</view>
						<view class="card__value">{{ result.subject.phone }}</view>
					</view>
					<view class="card__row">
						<view class="card__label">活动场次</view>
						<view class="card__value">{{ result.subject?.activityName || '--' }}</view>
					</view>
				</view>
			</view>

			<!-- 听力筛查问卷 -->
			<view class="card">
				<view class="card__title">
					<view class="card__title-icon">📋</view>
					<view class="card__title-text">听力筛查问卷</view>
				</view>
				<view v-if="result.questionnaireAnswers?.length" class="questionnaire-list">
					<view
						v-for="(qa, idx) in result.questionnaireAnswers"
						:key="idx"
						class="questionnaire-item"
					>
						<view class="questionnaire-item__question">
							{{ qa.questionOrder }}. {{ qa.questionTitle }}
						</view>
						<view class="questionnaire-item__answer">{{ qa.answerValue }}</view>
					</view>
				</view>
				<view v-else class="card__empty">
					<view class="card__empty-text">暂无问卷数据</view>
				</view>
			</view>

			<!-- 纯音听阈测试（有数据才渲染整块） -->
			<view v-if="audiogramData" class="card">
				<view class="card__title">
					<view class="card__title-icon">📊</view>
					<view class="card__title-text">纯音听阈测试 (dB HL)</view>
				</view>
				<view class="audiogram-table">
					<view class="audiogram-table__header">
						<view class="audiogram-table__cell">侧别</view>
						<view class="audiogram-table__cell" v-for="f in frequencies" :key="f">{{ f }}</view>
						<view class="audiogram-table__cell">平均</view>
					</view>
					<view v-for="curve in audiogramData" :key="curve.side" class="audiogram-table__row">
						<view class="audiogram-table__cell audiogram-table__cell--side" :class="`ear-${curve.side}`">
							{{ curve.side === 'left' ? '左耳' : '右耳' }}
						</view>
						<view
							v-for="f in frequencies"
							:key="f"
							class="audiogram-table__cell"
						>
							{{ getThreshold(curve, f) }}
						</view>
						<view class="audiogram-table__cell audiogram-table__cell--avg" :class="`ear-${curve.side}`">
							{{ calcAverage(curve) }}
						</view>
					</view>
				</view>
			</view>

			<!-- 言语识别率（有数据才渲染整块） -->
			<view v-if="srsData" class="card">
				<view class="card__title">
					<view class="card__title-icon">💬</view>
					<view class="card__title-text">言语识别率</view>
				</view>
				<view class="srs-grid">
					<view v-if="srsData.left !== undefined" class="srs-grid__item">
						<view class="srs-grid__label">左耳 SRS</view>
						<view class="srs-grid__value ear-left">{{ srsData.left }}%</view>
					</view>
					<view v-if="srsData.right !== undefined" class="srs-grid__item">
						<view class="srs-grid__label">右耳 SRS</view>
						<view class="srs-grid__value ear-right">{{ srsData.right }}%</view>
					</view>
				</view>
			</view>

			<!-- OAE+阻抗（有数据才渲染整块） -->
			<view v-if="oaeData" class="card">
				<view class="card__title">
					<view class="card__title-icon">📡</view>
					<view class="card__title-text">OAE + 阻抗检测</view>
				</view>
				<view class="oae-list">
					<view v-for="side in ['left', 'right']" :key="side" class="oae-item">
						<view class="oae-item__header">
							<view class="oae-item__dot" :class="`ear-${side}`"></view>
							<view class="oae-item__side">{{ side === 'left' ? '左耳' : '右耳' }}</view>
						</view>
						<view class="oae-item__grid">
							<!-- 声导抗有值才展示 -->
							<view v-if="oaeData[side]?.tympanometry" class="oae-item__row">
								<view class="oae-item__label">声导抗：</view>
								<view class="oae-item__value">{{ oaeData[side]?.tympanometry }}</view>
							</view>
							<!-- 耳声发射有值才展示（undefined=无该项数据） -->
							<view v-if="oaeData[side]?.oaePass !== undefined" class="oae-item__row">
								<view class="oae-item__label">耳声发射：</view>
								<view class="oae-item__value" :class="oaeData[side]?.oaePass ? 'text-green' : 'text-red'">
									{{ oaeData[side]?.oaePass ? '通过' : '未通过' }}
								</view>
							</view>
						</view>
					</view>
				</view>
			</view>

			<!-- 底部占位 -->
			<view class="result-bottom-space"></view>
			</view>
		</scroll-view>

		<!-- 底部按钮 -->
		<view class="result-footer">
			<view class="result-footer__btn" @click="goBack">
				<view class="result-footer__btn-text">返回</view>
			</view>
		</view>
	</view>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import PageHeader from '@/components/PageHeader.vue'
import { getAllResults } from '@/api/verification'

interface TestResult {
	itemCode?: string
	valueNum?: number | string | null
	valueStr?: string
}

interface AllResults {
	subject?: any
	testResults?: TestResult[]
	questionnaireAnswers?: any[]
}

const result = ref<AllResults>({})
const frequencies = [500, 1000, 2000, 4000, 8000]

// 按 itemCode 取数值（兼容 string/number）
function getNumByCode(results: TestResult[], code: string): number | undefined {
	const item = results.find((r) => r.itemCode === code)
	const v = item?.valueNum
	return v !== undefined && v !== null && v !== '' ? Number(v) : undefined
}

// 纯音听阈：按 PT_{freq}_{side} 解析成左右耳频率行（有任一频率值才返回该耳）
// sideCode: 后缀 L/R；displayName: 'left'/'right'（对齐模板 ear-left/ear-right CSS）
function parseAudiogramSide(results: TestResult[], sideCode: 'L' | 'R', displayName: 'left' | 'right') {
	const freq500 = getNumByCode(results, `PT_500_${sideCode}`)
	const freq1000 = getNumByCode(results, `PT_1000_${sideCode}`)
	const freq2000 = getNumByCode(results, `PT_2000_${sideCode}`)
	const freq4000 = getNumByCode(results, `PT_4000_${sideCode}`)
	const freq8000 = getNumByCode(results, `PT_8000_${sideCode}`)
	const pts = [freq500, freq1000, freq2000, freq4000, freq8000].filter(
		(v) => v !== undefined,
	) as number[]
	// 无任何频率值则该耳无数据
	if (pts.length === 0) return null
	const avg = Math.round(pts.reduce((s, v) => s + v, 0) / pts.length)
	return { side: displayName, freq500, freq1000, freq2000, freq4000, freq8000, avg }
}

const audiogramData = computed(() => {
	const results = result.value.testResults || []
	const left = parseAudiogramSide(results, 'L', 'left')
	const right = parseAudiogramSide(results, 'R', 'right')
	const curves = [left, right].filter(Boolean)
	return curves.length > 0 ? curves : null
})

const srsData = computed(() => {
	const results = result.value.testResults || []
	const left = getNumByCode(results, 'SRS_L')
	const right = getNumByCode(results, 'SRS_R')
	if (left === undefined && right === undefined) return null
	return { left, right }
})

const oaeData = computed(() => {
	const results = result.value.testResults || []
	// 阻抗 tympanometry（鼓室图类型，取 valueStr）
	const getStr = (code: string): string | undefined =>
		results.find((r) => r.itemCode === code)?.valueStr || undefined
	const leftTympanometry = getStr('IMP_TYMP_TYPE_L')
	const rightTympanometry = getStr('IMP_TYMP_TYPE_R')
	// OAE 各频率通过/未通过（valueStr=pass/fail）
	const parseOaePass = (freq: string, side: 'L' | 'R'): boolean | undefined => {
		const v = getStr(`OAE_RESULT_${freq}_${side}`)
		return v !== undefined ? v.toLowerCase() === 'pass' : undefined
	}
	const leftOaePass = [parseOaePass('00', 'L'), parseOaePass('01', 'L'), parseOaePass('02', 'L'), parseOaePass('03', 'L')].filter((v) => v !== undefined)
	const rightOaePass = [parseOaePass('00', 'R'), parseOaePass('01', 'R'), parseOaePass('02', 'R'), parseOaePass('03', 'R')].filter((v) => v !== undefined)
	const left = { tympanometry: leftTympanometry, oaePass: leftOaePass.length > 0 ? leftOaePass.every(Boolean) : undefined }
	const right = { tympanometry: rightTympanometry, oaePass: rightOaePass.length > 0 ? rightOaePass.every(Boolean) : undefined }
	// 两耳都无阻抗且无 OAE 则无数据
	const hasLeft = left.tympanometry !== undefined || left.oaePass !== undefined
	const hasRight = right.tympanometry !== undefined || right.oaePass !== undefined
	if (!hasLeft && !hasRight) return null
	return { left, right }
})

function getThreshold(curve: any, freq: number): string {
	const key = `freq${freq}`
	const v = curve[key]
	return v !== undefined && v !== null ? String(v) : '--'
}

function calcAverage(curve: any): string {
	return curve.avg !== undefined ? String(curve.avg) : '--'
}

onMounted(async () => {
	const pages = getCurrentPages()
	const currentPage = pages[pages.length - 1] as any
	const subjectId = currentPage.options?.subjectId

	if (!subjectId) {
		uni.showToast({ title: '缺少受试者ID', icon: 'none' })
		return
	}

	try {
		const res = await getAllResults(Number(subjectId))
		if (res.data) {
			result.value = res.data
		}
	} catch (err: any) {
		uni.showToast({ title: err?.message || '加载失败', icon: 'none' })
	}
})

function goBack() {
	uni.navigateBack({ delta: 1 })
}
</script>

<style scoped>
.result-page {
	display: flex;
	flex-direction: column;
	height: 100vh;
	background-color: #f3f4f6;
}

.result-content {
	flex: 1;
	overflow: hidden;
	width: 100%;
	box-sizing: border-box;
}

/* scroll-view 内 %/calc/margin-auto 右侧均会失效（100% 解析为 scrollWidth 而非视口宽）。
   用 vw 视口单位 + 固定左右 margin 强制对称留白 */
.result-content__inner {
	width: calc(100vw - 48rpx);
	margin: 24rpx 24rpx;
	box-sizing: border-box;
}

.card {
	background-color: #ffffff;
	border-radius: 32rpx;
	margin-bottom: 24rpx;
	padding: 32rpx;
	box-sizing: border-box;
	box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.03);
}

.card__title {
	display: flex;
	align-items: center;
	gap: 16rpx;
	margin-bottom: 24rpx;
}

.card__title-icon {
	font-size: 40rpx;
}

.card__title-text {
	font-size: 32rpx;
	font-weight: bold;
	color: #333333;
}

.card__list {
	display: flex;
	flex-direction: column;
}

.card__row {
	display: flex;
	justify-content: space-between;
	padding: 16rpx 0;
	border-bottom: 2rpx solid #f3f4f6;
}

.card__row:last-child {
	border-bottom: none;
}

.card__label {
	font-size: 28rpx;
	color: #666666;
}

.card__value {
	font-size: 28rpx;
	color: #333333;
	font-weight: 500;
}

.card__empty {
	padding: 32rpx 0;
	text-align: center;
}

.card__empty-text {
	font-size: 26rpx;
	color: #9ca3af;
}

.questionnaire-list {
	display: flex;
	flex-direction: column;
}

.questionnaire-item {
	padding: 16rpx 0;
	border-bottom: 2rpx solid #f9fafb;
}

.questionnaire-item:last-child {
	border-bottom: none;
}

.questionnaire-item__question {
	font-size: 24rpx;
	color: #6b7280;
	margin-bottom: 8rpx;
}

.questionnaire-item__answer {
	font-size: 28rpx;
	font-weight: 500;
	color: #111827;
}

.audiogram-table {
	overflow-x: auto;
	/* 表格宽度限制在卡片内容区内，防止右侧 border 溢出导致右边无留白 */
	width: 100%;
	box-sizing: border-box;
}

.audiogram-table__header {
	display: flex;
	background-color: #fff5f2;
	border-radius: 8rpx 8rpx 0 0;
}

.audiogram-table__header .audiogram-table__cell {
	color: #FF6B35;
	font-weight: 600;
	font-size: 22rpx;
	border: 2rpx solid #ffece6;
}

.audiogram-table__row {
	display: flex;
}

.audiogram-table__cell {
	flex: 1;
	/* border-box 保证 border 计入宽度，避免最后一列溢出卡片右内边距 */
	box-sizing: border-box;
	padding: 16rpx 8rpx;
	text-align: center;
	font-size: 24rpx;
	color: #444444;
	border: 2rpx solid #f3f4f6;
	min-width: 0;
}

.audiogram-table__cell--side {
	flex: 0 0 96rpx;
	font-weight: bold;
}

.audiogram-table__cell--avg {
	background-color: #f9fafb;
	font-weight: bold;
}

.ear-left {
	color: #3b82f6;
}

.ear-right {
	color: #ef4444;
}

.srs-grid {
	display: grid;
	grid-template-columns: 1fr 1fr;
	gap: 24rpx;
}

.srs-grid__item {
	display: flex;
	flex-direction: column;
	align-items: center;
	padding: 24rpx;
	background-color: #f9fafb;
	border-radius: 16rpx;
}

.srs-grid__label {
	font-size: 24rpx;
	color: #6b7280;
	margin-bottom: 12rpx;
}

.srs-grid__value {
	font-size: 40rpx;
	font-weight: bold;
}

.oae-list {
	display: flex;
	flex-direction: column;
	gap: 24rpx;
}

.oae-item {
	background-color: #f9fafb;
	padding: 24rpx;
	border-radius: 16rpx;
}

.oae-item__header {
	display: flex;
	align-items: center;
	gap: 12rpx;
	margin-bottom: 16rpx;
}

.oae-item__dot {
	width: 16rpx;
	height: 16rpx;
	border-radius: 50%;
}

.oae-item__dot.ear-left {
	background-color: #3b82f6;
}

.oae-item__dot.ear-right {
	background-color: #ef4444;
}

.oae-item__side {
	font-size: 24rpx;
	font-weight: bold;
	color: #333;
}

.oae-item__grid {
	display: grid;
	grid-template-columns: 1fr 1fr;
	gap: 12rpx;
}

.oae-item__row {
	display: flex;
	justify-content: space-between;
	padding-bottom: 8rpx;
	border-bottom: 2rpx solid #ffffff;
}

.oae-item__label {
	font-size: 22rpx;
	color: #6b7280;
}

.oae-item__value {
	font-size: 22rpx;
	font-weight: 500;
	color: #333;
}

.text-green {
	color: #16a34a;
}

.text-red {
	color: #dc2626;
}

.result-bottom-space {
	height: 160rpx;
}

.result-footer {
	padding: 24rpx 32rpx;
	padding-bottom: calc(24rpx + env(safe-area-inset-bottom));
	background-color: #ffffff;
	border-top: 2rpx solid #f3f4f6;
}

.result-footer__btn {
	width: 100%;
	padding: 24rpx 0;
	background-color: #FF6B35;
	border-radius: 24rpx;
	text-align: center;
}

.result-footer__btn:active {
	opacity: 0.9;
}

.result-footer__btn-text {
	font-size: 30rpx;
	font-weight: bold;
	color: #ffffff;
}
</style>
