import { defineStore } from 'pinia'
import { ref } from 'vue'

export type Identity = 'resident' | 'shop' | 'enterprise'

export const useUserStore = defineStore('user', () => {
  const phone = ref('')
  const token = ref(uni.getStorageSync('token') || '')
  const refreshToken = ref(uni.getStorageSync('refreshToken') || '')
  const userInfo = ref(uni.getStorageSync('userInfo') || {
    name: '',
    phone: '',
    avatar: '',
  })
  const identity = ref<Identity>(uni.getStorageSync('identity') || 'resident')
  const isLoggedIn = ref(false)

  function setToken(val: string) {
    token.value = val
    uni.setStorageSync('token', val)
    isLoggedIn.value = true
  }

  function setRefreshToken(val: string) {
    refreshToken.value = val
    uni.setStorageSync('refreshToken', val)
  }

  function setTokens(access: string, refresh: string) {
    setToken(access)
    setRefreshToken(refresh)
  }

  function setPhone(val: string) {
    phone.value = val
    userInfo.value.phone = val
  }

  function clearToken() {
    token.value = ''
    refreshToken.value = ''
    uni.removeStorageSync('token')
    uni.removeStorageSync('refreshToken')
  }

  function setUserInfo(info: Partial<typeof userInfo.value>) {
    Object.assign(userInfo.value, info)
    uni.setStorageSync('userInfo', userInfo.value)
    if (info.phone !== undefined) {
      phone.value = info.phone
    }
  }

  function setIdentity(val: Identity) {
    identity.value = val
    uni.setStorageSync('identity', val)
  }

  function logout() {
    clearToken()
    isLoggedIn.value = false
    uni.removeStorageSync('identity')
    identity.value = 'resident'
    phone.value = ''
    userInfo.value = { name: '', phone: '', avatar: '' }
    uni.removeStorageSync('userInfo')
  }

  return {
    phone, token, refreshToken, identity, userInfo, isLoggedIn,
    setToken, setRefreshToken, setTokens, setPhone, clearToken, setUserInfo, setIdentity, logout,
  }
})
