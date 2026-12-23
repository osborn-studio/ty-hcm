<!--
  优惠券核销扫码页（CV-02，专用入口）
  与回访核销 scan.vue 隔离：parseCouponCode 只认 {"t":"VC","code"}（CV-R15 非 VC 类型拒，不路由他流）
-->
<template>
	<view class="scan-page">
		<PageHeader title="优惠券核销" variant="light" />

		<scroll-view scroll-y class="scan-scroll">
			<view class="scan-content">
				<!-- 扫码区域 -->
				<view v-if="!showInput" class="scan-card">
					<view class="scan-card__icon">🎟️</view>
					<view class="scan-card__title">扫描优惠券二维码</view>
					<view class="scan-card__desc">请将顾客出示的优惠券对准拍摄</view>

					<view class="scan-card__btn" @click="handleScan">
						<view class="scan-card__btn-text">开始扫码</view>
					</view>

					<view class="scan-card__toggle" @click="showInput = true">
						<view class="scan-card__toggle-icon">⌨️</view>
						<view class="scan-card__toggle-text">手动输入券码</view>
					</view>
				</view>

				<!-- 手动输入区域 -->
				<view v-else class="input-card">
					<view class="input-card__header">
						<view class="input-card__back" @click="showInput = false">‹</view>
						<view class="input-card__title">手动输入券码</view>
					</view>

					<view class="input-card__field">
						<view class="input-card__label">券码（8位数字）</view>
						<view class="input-card__input-wrap">
							<input
								v-model="couponCode"
								type="number"
								maxlength="8"
								class="input-card__input"
								placeholder="请输入券码"
								placeholder-class="input-card__placeholder"
							/>
						</view>
					</view>

					<view
						class="input-card__btn"
						:class="couponCode.length === 8 ? 'input-card__btn--active' : 'input-card__btn--disabled'"
						@click="handleConfirmInput"
					>
						<view class="input-card__btn-text">查询并核销</view>
					</view>

					<view class="input-card__tip">* 仅识别优惠券二维码；受试者核销码请用「扫码核销」入口</view>
				</view>
			</view>
		</scroll-view>

		<AlertModal
			:visible="alertShow"
			:message="alertMessage"
			:type="alertType"
			@close="alertShow = false"
		/>
	</view>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import jsQR from 'jsqr'
import PageHeader from '@/components/PageHeader.vue'
import AlertModal from '@/components/AlertModal.vue'
import { getCouponByCode } from '@/api/coupon'

const showInput = ref(false)
const couponCode = ref('')

const alertShow = ref(false)
const alertMessage = ref('')
const alertType = ref<'success' | 'error' | 'info'>('info')

function showAlert(message: string, type: 'success' | 'error' | 'info' = 'info') {
	alertMessage.value = message
	alertType.value = type
	alertShow.value = true
}

// 判断是否为 H5 环境
function isH5(): boolean {
	// #ifdef H5
	return true
	// #endif
	// #ifndef H5
	return false
	// #endif
}

// 扫码
async function handleScan() {
	if (isH5()) {
		const input = document.createElement('input')
		input.type = 'file'
		input.accept = 'image/*'
		input.setAttribute('capture', 'environment')
		input.style.display = 'none'
		input.addEventListener('change', handleCameraFile as any)
		document.body.appendChild(input)
		input.click()
		return
	}

	try {
		const res = await new Promise<any>((resolve, reject) => {
			uni.scanCode({
				onlyFromCamera: true,
				scanType: ['qrCode', 'barCode'],
				success: resolve,
				fail: reject,
			})
		})
		const code = parseCouponCode(res.result || '')
		if (!code) {
			showAlert('请扫描优惠券二维码', 'error')
			return
		}
		couponCode.value = code
		await navigateToVerify(code)
	} catch (err: any) {
		if (err.errMsg?.includes('cancel')) return
		showAlert('扫码失败，请重试或使用手动输入', 'error')
	}
}

// H5 拍照后解码二维码
async function handleCameraFile(event: Event) {
	const input = event.target as HTMLInputElement
	const file = input.files?.[0]
	if (input.parentNode) input.parentNode.removeChild(input)
	if (!file) return

	try {
		const dataUrl = await fileToDataUrl(file)
		const raw = await decodeQRFromImage(dataUrl)
		if (!raw) {
			showAlert('未能识别二维码，请重试', 'error')
			return
		}
		const code = parseCouponCode(raw)
		if (!code) {
			showAlert('请扫描优惠券二维码', 'error')
			return
		}
		couponCode.value = code
		await navigateToVerify(code)
	} catch {
		showAlert('图片识别失败，请手动输入', 'error')
	}
}

function fileToDataUrl(file: File): Promise<string> {
	return new Promise((resolve, reject) => {
		const reader = new FileReader()
		reader.onload = () => resolve(reader.result as string)
		reader.onerror = reject
		reader.readAsDataURL(file)
	})
}

function decodeQRFromImage(dataUrl: string): Promise<string | null> {
	return new Promise((resolve) => {
		const img = new Image()
		img.onload = () => {
			const canvas = document.createElement('canvas')
			canvas.width = img.width
			canvas.height = img.height
			const ctx = canvas.getContext('2d')
			if (!ctx) {
				resolve(null)
				return
			}
			ctx.drawImage(img, 0, 0)
			const imageData = ctx.getImageData(0, 0, canvas.width, canvas.height)
			const result = jsQR(imageData.data, imageData.width, imageData.height)
			resolve(result ? result.data : null)
		}
		img.onerror = () => resolve(null)
		img.src = dataUrl
	})
}

// 解析券码：只认类型标签 JSON {"t":"VC","code":/^\d{8}$/}（CV-R15 专用入口，非 VC 类型一律拒）
function parseCouponCode(raw: string): string | null {
	const trimmed = raw.trim()
	// 非 JSON（纯数字回访核销码等）在此专用入口直接拦截，不路由他流
	if (!trimmed.startsWith('{')) return null
	try {
		const data = JSON.parse(trimmed)
		if (data.t === 'VC' && typeof data.code === 'string' && /^\d{8}$/.test(data.code)) {
			return data.code
		}
	} catch {
		// 非 JSON
	}
	return null
}

// 确认手动输入
async function handleConfirmInput() {
	if (couponCode.value.length !== 8) {
		showAlert('请输入8位券码', 'error')
		return
	}
	await navigateToVerify(couponCode.value)
}

// 反查券预览 → 跳券核销确认页（storage key 独立，不串回访核销流）
async function navigateToVerify(code: string) {
	try {
		const res = await getCouponByCode(code)
		if (res.data) {
			uni.setStorageSync('currentCouponCode', code)
			uni.setStorageSync('currentCouponPreview', JSON.stringify(res.data))
			uni.navigateTo({ url: `/pages/verify-coupon/verify?code=${code}` })
		}
	} catch (err: any) {
		const msg = err?.message || err?.msg || '券码无效'
		showAlert(msg, 'error')
	}
}
</script>

<style scoped>
.scan-page {
	display: flex;
	flex-direction: column;
	height: 100vh;
	background-color: #f8f9fb;
}
.scan-scroll {
	flex: 1;
	overflow: hidden;
}
.scan-content {
	padding: 32rpx;
}
.scan-card {
	background-color: #ffffff;
	border-radius: 32rpx;
	padding: 64rpx 48rpx;
	box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.03);
	display: flex;
	flex-direction: column;
	align-items: center;
}
.scan-card__icon {
	font-size: 96rpx;
	margin-bottom: 24rpx;
}
.scan-card__title {
	font-size: 36rpx;
	font-weight: bold;
	color: #111827;
	margin-bottom: 16rpx;
}
.scan-card__desc {
	font-size: 26rpx;
	color: #9ca3af;
	text-align: center;
	margin-bottom: 48rpx;
}
.scan-card__btn {
	width: 100%;
	padding: 28rpx 0;
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	border-radius: 24rpx;
	text-align: center;
	box-shadow: 0 8rpx 24rpx rgba(255, 107, 53, 0.3);
}
.scan-card__btn:active {
	transform: scale(0.97);
}
.scan-card__btn-text {
	font-size: 32rpx;
	font-weight: 500;
	color: #ffffff;
}
.scan-card__toggle {
	margin-top: 48rpx;
	display: flex;
	align-items: center;
	gap: 12rpx;
}
.scan-card__toggle:active {
	opacity: 0.7;
}
.scan-card__toggle-icon {
	font-size: 32rpx;
}
.scan-card__toggle-text {
	font-size: 28rpx;
	color: #FF6B35;
	font-weight: 500;
}
.input-card {
	background-color: #ffffff;
	border-radius: 32rpx;
	padding: 48rpx;
	box-shadow: 0 2rpx 8rpx rgba(0, 0, 0, 0.03);
}
.input-card__header {
	display: flex;
	align-items: center;
	gap: 24rpx;
	margin-bottom: 48rpx;
}
.input-card__back {
	font-size: 48rpx;
	color: #9ca3af;
	font-weight: bold;
	padding: 8rpx 16rpx;
}
.input-card__back:active {
	opacity: 0.7;
}
.input-card__title {
	font-size: 32rpx;
	font-weight: bold;
	color: #111827;
}
.input-card__field {
	margin-bottom: 48rpx;
}
.input-card__label {
	font-size: 24rpx;
	color: #9ca3af;
	margin-bottom: 16rpx;
}
.input-card__input-wrap {
	width: 100%;
	position: relative;
}
.input-card__input {
	width: 100%;
	height: 96rpx;
	padding: 0 32rpx;
	background-color: #f9fafb;
	border: 2rpx solid #e5e7eb;
	border-radius: 24rpx;
	font-size: 32rpx;
	color: #111827;
	box-sizing: border-box;
	text-align: center;
	letter-spacing: 8rpx;
	outline: none;
	-webkit-appearance: none;
	appearance: none;
}
.input-card__input:focus {
	border-color: #FF6B35;
	background-color: #ffffff;
}
.input-card__placeholder {
	color: #d1d5db;
	font-size: 28rpx;
}
.input-card__btn {
	width: 100%;
	padding: 24rpx 0;
	border-radius: 24rpx;
	text-align: center;
}
.input-card__btn--active {
	background: linear-gradient(135deg, #FF6B35 0%, #FF9F67 100%);
	box-shadow: 0 8rpx 24rpx rgba(255, 107, 53, 0.3);
}
.input-card__btn--active:active {
	transform: scale(0.97);
}
.input-card__btn--disabled {
	background-color: #d1d5db;
}
.input-card__btn-text {
	font-size: 30rpx;
	font-weight: 500;
	color: #ffffff;
}
.input-card__tip {
	margin-top: 32rpx;
	font-size: 24rpx;
	color: #9ca3af;
	line-height: 1.5;
}
</style>
