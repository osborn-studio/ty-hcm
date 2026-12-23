<template>
  <view class="login-page">
    <!-- Header -->
    <view class="login-header">
      <view class="login-logo">
        <text class="login-logo__emoji">🏠</text>
      </view>
      <text class="login-title">欢迎登录</text>
    </view>

    <!-- Login Form -->
    <view class="login-form">
      <text class="login-form__heading">授权登录</text>
      <text class="login-form__desc">使用手机号一键登录</text>

      <!-- Loading State -->
      <view v-if="loading" class="login-loading">
        <text class="login-loading__text">正在处理授权...</text>
      </view>

      <!-- WeChat Login Button -->
      <button
        v-else
        open-type="getPhoneNumber"
        @getphonenumber="handleWechatLogin"
        class="login-submit-btn login-submit-btn--active"
      >
        手机号快捷登录
      </button>

      <!-- Agreement -->
      <view class="login-agreement">
        <checkbox :checked="agreed" @tap="agreed = !agreed" class="login-agreement__checkbox" />
        <text class="login-agreement__text">
          授权即表示同意<text class="login-agreement__link" @tap="openPrivacyPolicy">《隐私政策》</text>
        </text>
      </view>
    </view>

    <!-- Footer -->
    <view class="login-footer">
      <text class="login-footer__text">holo-auri-care</text>
    </view>
  </view>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useUserStore } from '@/stores/user'
import { wechatLogin, wechatLoginWithManualPhone } from '@/api/login'

const userStore = useUserStore()

const loading = ref(false)
const agreed = ref(false)

/** 打开《隐私政策》：小程序端调微信官方隐私保护指引；H5 端降级打开微信隐私协议网页 */
const openPrivacyPolicy = () => {
  // #ifdef MP-WEIXIN
  const w: any = typeof wx !== 'undefined' ? wx : undefined
  if (w && typeof w.openPrivacyContract === 'function') {
    w.openPrivacyContract({
      fail: () => {
        uni.showToast({ title: '暂时无法打开隐私政策', icon: 'none' })
      },
    })
  } else {
    uni.showToast({ title: '当前微信版本过低，请升级后查看', icon: 'none' })
  }
  // #endif
  // #ifdef H5
  window.open('https://weixin.qq.com/cgi-bin/readtemplate?lang=zh_CN&t=weixin_agreement&s=privacy')
  // #endif
}

onMounted(() => {
  // 已登录则直接跳转首页
  if (uni.getStorageSync('token')) {
    uni.reLaunch({ url: '/pages/home/home' })
  }
})

const handleWechatLogin = async (e: any) => {
  console.log('[WechatLogin] getphonenumber event detail:', JSON.stringify(e.detail))

  if (!agreed.value) {
    uni.showToast({ title: '请先同意隐私政策', icon: 'none' })
    return
  }

  const errMsg = e.detail?.errMsg || ''
  const phoneCode = e.detail?.code || ''

  // 如果 getPhoneNumber 成功，走正常流程
  if (errMsg === 'getPhoneNumber:ok' && phoneCode) {
    await doWechatLoginWithPhoneCode(phoneCode)
    return
  }

  // getPhoneNumber 失败 → 降级：手动输入手机号
  console.log('[WechatLogin] getPhoneNumber not available, falling back to manual input')

  const phoneRes: any = await new Promise((resolve) => {
    uni.showModal({
      title: '请输入手机号',
      editable: true,
      placeholderText: '请输入您的11位手机号',
      content: '',
      success: resolve,
    })
  })

  if (!phoneRes.confirm || !phoneRes.content) {
    uni.showToast({ title: '已取消', icon: 'none' })
    return
  }

  const phone = phoneRes.content.trim()
  if (!/^1\d{10}$/.test(phone)) {
    uni.showToast({ title: '请输入正确的11位手机号', icon: 'none' })
    return
  }

  await doWechatLoginWithManualPhone(phone)
}

/** 正常流程：通过 getPhoneNumber 获取的 code 登录 */
const doWechatLoginWithPhoneCode = async (phoneCode: string) => {
  loading.value = true
  try {
    const loginRes: any = await new Promise((resolve, reject) => {
      uni.login({
        provider: 'weixin',
        success: resolve,
        fail: reject,
      })
    })

    console.log('[WechatLogin] wx.login code:', loginRes.code)
    const res: any = await wechatLogin(loginRes.code, phoneCode)
    console.log('[WechatLogin] API response:', JSON.stringify(res))

    const data = res?.data || res

    if (data?.accessToken) {
      afterLoginSuccess(data)
    } else {
      console.error('[WechatLogin] No accessToken in response:', data)
      uni.showToast({ title: '登录失败，请重试', icon: 'none' })
    }
  } catch (err: any) {
    console.error('[WechatLogin] Login error:', JSON.stringify(err), err)
    uni.showToast({ title: err?.message || err?.errorMessage || '登录失败', icon: 'none', duration: 3000 })
  } finally {
    loading.value = false
  }
}

/** 降级流程：手动输入手机号登录 */
const doWechatLoginWithManualPhone = async (phone: string) => {
  loading.value = true
  try {
    const loginRes: any = await new Promise((resolve, reject) => {
      uni.login({
        provider: 'weixin',
        success: resolve,
        fail: reject,
      })
    })

    const res: any = await wechatLoginWithManualPhone(loginRes.code, phone)
    const data = res?.data || res

    if (data?.accessToken) {
      afterLoginSuccess(data)
    } else {
      uni.showToast({ title: '登录失败，请重试', icon: 'none' })
    }
  } catch (err: any) {
    uni.showToast({ title: err?.message || '登录失败', icon: 'none' })
  } finally {
    loading.value = false
  }
}

/** 登录成功后的统一处理 */
const afterLoginSuccess = (data: any) => {
  userStore.setTokens(data.accessToken, data.refreshToken || '')

  if (data.userInfo) {
    userStore.setUserInfo({
      name: data.userInfo.name || '微信用户',
      phone: data.userInfo.phone || data.userInfo.mobile || '',
      avatar: data.userInfo.avatar || '',
    })
  }

  uni.reLaunch({ url: '/pages/home/home' })
}
</script>

<style scoped>
.login-page {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background-image: linear-gradient(to bottom right, #fff7ed, #ffedd5);
}

/* --- Header --- */
.login-header {
  padding-top: 128rpx;
  padding-left: 48rpx;
  padding-right: 48rpx;
  text-align: center;
  margin-bottom: 96rpx;
}

.login-logo {
  width: 192rpx;
  height: 192rpx;
  background-color: #FF6B35;
  border-radius: 48rpx;
  margin: 0 auto 48rpx;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 20rpx 50rpx rgba(0, 0, 0, 0.15);
}

.login-logo__emoji {
  font-size: 80rpx;
}

.login-title {
  display: block;
  font-size: 48rpx;
  font-weight: bold;
  color: #111827;
  margin-bottom: 16rpx;
}

/* --- Form --- */
.login-form {
  flex: 1;
  background-color: #ffffff;
  border-radius: 48rpx 48rpx 0 0;
  padding: 64rpx 48rpx;
}

.login-form__heading {
  display: block;
  font-size: 40rpx;
  font-weight: 500;
  color: #111827;
  margin-bottom: 16rpx;
}

.login-form__desc {
  display: block;
  font-size: 28rpx;
  color: #6b7280;
  margin-bottom: 64rpx;
}

/* --- Loading --- */
.login-loading {
  width: 100%;
  padding: 32rpx 0;
  text-align: center;
}

.login-loading__text {
  font-size: 30rpx;
  color: #6b7280;
}

/* --- Submit Button --- */
.login-submit-btn {
  width: 100%;
  padding: 32rpx 0;
  border-radius: 32rpx;
  font-size: 34rpx;
  font-weight: 500;
  color: #ffffff;
  box-shadow: 0 20rpx 50rpx rgba(0, 0, 0, 0.15);
  border: none;
  line-height: normal;
}

.login-submit-btn::after {
  border: none;
}

.login-submit-btn--active {
  background-color: #FF6B35;
}

/* --- Agreement --- */
.login-agreement {
  display: flex;
  align-items: flex-start;
  gap: 16rpx;
  padding-top: 32rpx;
}

.login-agreement__checkbox {
  margin-top: 4rpx;
  flex-shrink: 0;
}

.login-agreement__text {
  font-size: 24rpx;
  color: #6b7280;
  line-height: 1.6;
}

.login-agreement__link {
  color: #FF6B35;
}

/* --- Footer --- */
.login-footer {
  background-color: #ffffff;
  padding: 48rpx;
  text-align: center;
}

.login-footer__text {
  font-size: 24rpx;
  color: #9ca3af;
}
</style>
