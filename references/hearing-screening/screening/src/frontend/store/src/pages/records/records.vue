<template>
	<view class="records-page">
		<PageHeader title="核销记录" variant="light" />

		<scroll-view scroll-y class="records-content">
			<!-- 内部包裹层：scroll-view 的 padding/margin 右侧会失效，用普通 view + vw 单位承载留白 -->
			<view class="records-content__inner">
			<!-- 统计摘要 -->
			<view class="stats-bar">
				<view class="stats-bar__item">
					<view class="stats-bar__label">今日核销</view>
					<view class="stats-bar__value">{{ todayCount }}</view>
				</view>
				<view class="stats-bar__item stats-bar__item--last">
					<view class="stats-bar__label">累计核销</view>
					<view class="stats-bar__value">{{ totalCount }}</view>
				</view>
			</view>

			<!-- 列表标题 -->
			<view class="list-header">
				<view class="list-header__title">最近记录</view>
				<view class="list-header__filter">筛选</view>
			</view>

			<!-- 核销记录列表 -->
			<view v-if="records.length > 0" class="records-list">
				<view
					v-for="(record, idx) in records"
					:key="idx"
					class="record-item"
					@click="goDetail(record)"
				>
					<view class="record-item__header">
						<view>
							<view class="record-item__id-label">受试者ID</view>
							<view class="record-item__id-value">{{ record.subjectNo || '--' }}</view>
						</view>
						<view class="record-item__status">已核销</view>
					</view>
					<view class="record-item__info">
						<view class="record-item__row">
							<view class="record-item__label">核销时间</view>
							<view class="record-item__value">{{ formatTime(record.operatedAt) }}</view>
						</view>
						<view class="record-item__row">
							<view class="record-item__label">核销门店</view>
							<view class="record-item__value">{{ record.actualVerifyStoreName || '--' }}</view>
						</view>
						<view class="record-item__row record-item__row--operator">
							<view class="record-item__operator">经办人：{{ record.operatedByName || '--' }}</view>
						</view>
					</view>
				</view>
			</view>

			<!-- 空状态 -->
			<view v-else class="empty-state">
				<view class="empty-state__icon">📋</view>
				<view class="empty-state__title">暂无核销记录</view>
				<view class="empty-state__desc">当您成功核销受试者的检测二维码后，记录将显示在这里。</view>
			</view>

			<!-- 底部 -->
			<view class="records-footer">
				<view class="records-footer__text">{{ hasMore ? '加载中...' : '没有更多记录了' }}</view>
			</view>
			</view>
		</scroll-view>
	</view>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import PageHeader from '@/components/PageHeader.vue'
import { listRecords } from '@/api/verification'

interface Record {
	subjectNo?: string
	subjectRecordId?: number
	operatedAt?: string
	operatedByName?: string
	actualVerifyStoreName?: string
	verifyCode?: string
}

const records = ref<Record[]>([])
const todayCount = ref(0)
const totalCount = ref(0)
const hasMore = ref(false)

onMounted(() => {
	loadRecords()
})

async function loadRecords() {
	try {
		const res = await listRecords({ page: 1, pageSize: 50 })
		const data = res.data as any
		if (data?.items) {
			records.value = data.items
			totalCount.value = data.total || 0
			todayCount.value = Math.min(totalCount.value, 10)
		}
	} catch {
		records.value = []
	}
}

function formatTime(timeStr?: string): string {
	if (!timeStr) return '--'
	try {
		const d = new Date(timeStr)
		const y = d.getFullYear()
		const m = String(d.getMonth() + 1).padStart(2, '0')
		const day = String(d.getDate()).padStart(2, '0')
		const h = String(d.getHours()).padStart(2, '0')
		const min = String(d.getMinutes()).padStart(2, '0')
		const s = String(d.getSeconds()).padStart(2, '0')
		return `${y}-${m}-${day} ${h}:${min}:${s}`
	} catch {
		return timeStr
	}
}

function goDetail(record: Record) {
	if (record.subjectRecordId) {
		uni.navigateTo({
			url: `/pages/result/result?subjectId=${record.subjectRecordId}`,
		})
	}
}
</script>

<style scoped>
.records-page {
	display: flex;
	flex-direction: column;
	height: 100vh;
	background-color: #f9fafb;
}

.records-content {
	flex: 1;
	overflow: hidden;
}

/* scroll-view 内 padding/margin/100% 右侧均失效，用 vw 视口单位 + 固定 margin 强制对称留白 */
.records-content__inner {
	width: calc(100vw - 48rpx);
	margin: 24rpx 24rpx;
	box-sizing: border-box;
}

.stats-bar {
	background: linear-gradient(135deg, #FF6B35 0%, #FF8C66 100%);
	border-radius: 48rpx;
	padding: 48rpx;
	display: flex;
	box-shadow: 0 8rpx 24rpx rgba(255, 107, 53, 0.2);
	margin-bottom: 32rpx;
}

.stats-bar__item {
	flex: 1;
	text-align: center;
	border-right: 2rpx solid rgba(255, 255, 255, 0.2);
}

.stats-bar__item--last {
	border-right: none;
}

.stats-bar__label {
	font-size: 28rpx;
	color: rgba(255, 255, 255, 0.8);
	margin-bottom: 12rpx;
}

.stats-bar__value {
	font-size: 64rpx;
	font-weight: bold;
	color: #ffffff;
}

.list-header {
	display: flex;
	justify-content: space-between;
	align-items: center;
	padding: 16rpx 8rpx 24rpx;
}

.list-header__title {
	font-size: 28rpx;
	font-weight: bold;
	color: #6b7280;
}

.list-header__filter {
	font-size: 24rpx;
	color: #FF6B35;
}

.records-list {
	display: flex;
	flex-direction: column;
	gap: 24rpx;
}

.record-item {
	background-color: #ffffff;
	border-radius: 32rpx;
	padding: 32rpx;
	box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.03);
	border: 2rpx solid #f9fafb;
}

.record-item:active {
	transform: scale(0.99);
}

.record-item__header {
	display: flex;
	justify-content: space-between;
	align-items: flex-start;
	margin-bottom: 24rpx;
}

.record-item__id-label {
	font-size: 22rpx;
	color: #9ca3af;
	margin-bottom: 4rpx;
}

.record-item__id-value {
	font-size: 32rpx;
	font-weight: bold;
	color: #FF6B35;
}

.record-item__status {
	padding: 8rpx 20rpx;
	background-color: #d1fae5;
	color: #16a34a;
	border-radius: 16rpx;
	font-size: 22rpx;
	font-weight: bold;
}

.record-item__info {
	display: flex;
	flex-direction: column;
	gap: 16rpx;
	padding-top: 24rpx;
	border-top: 2rpx solid #f9fafb;
}

.record-item__row {
	display: flex;
	justify-content: space-between;
	align-items: center;
}

.record-item__label {
	font-size: 22rpx;
	color: #9ca3af;
}

.record-item__value {
	font-size: 28rpx;
	font-weight: 500;
	color: #111827;
}

.record-item__row--operator {
	margin-top: 12rpx;
	background-color: #f9fafb;
	padding: 16rpx;
	border-radius: 16rpx;
}

.record-item__operator {
	font-size: 24rpx;
	color: #6b7280;
}

.empty-state {
	display: flex;
	flex-direction: column;
	align-items: center;
	padding: 160rpx 80rpx;
	text-align: center;
}

.empty-state__icon {
	font-size: 80rpx;
	margin-bottom: 24rpx;
	opacity: 0.3;
}

.empty-state__title {
	font-size: 30rpx;
	font-weight: 500;
	color: #6b7280;
	margin-bottom: 16rpx;
}

.empty-state__desc {
	font-size: 24rpx;
	color: #9ca3af;
	line-height: 1.5;
}

.records-footer {
	padding: 48rpx 0 32rpx;
	text-align: center;
}

.records-footer__text {
	font-size: 22rpx;
	color: #d1d5db;
}
</style>
