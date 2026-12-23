/**
 * 用户状态管理
 * 存储 token / 店员信息 / 门店信息
 */
import { defineStore } from 'pinia'

// 店员信息
export interface StaffInfo {
	id: number
	name: string
	username: string
	phone?: string
	storeId?: number
	storeName?: string
	role: string
}

interface UserState {
	token: string
	refreshToken: string
	staffInfo: StaffInfo | null
	mustChangePassword: boolean
}

export const useUserStore = defineStore('user', {
	state: (): UserState => ({
		token: uni.getStorageSync('token') || '',
		refreshToken: uni.getStorageSync('refreshToken') || '',
		staffInfo: null,
		mustChangePassword: false,
	}),

	getters: {
		isLoggedIn: (state) => !!state.token,
		displayName: (state) => state.staffInfo?.name || '店员',
		currentStoreId: (state) => state.staffInfo?.storeId,
		currentStoreName: (state) => state.staffInfo?.storeName,
	},

	actions: {
		login(data: {
			accessToken: string
			refreshToken?: string
			staffInfo: StaffInfo
			mustChangePassword?: boolean
		}) {
			this.token = data.accessToken
			this.refreshToken = data.refreshToken || ''
			this.staffInfo = data.staffInfo
			this.mustChangePassword = data.mustChangePassword || false

			uni.setStorageSync('token', this.token)
			uni.setStorageSync('refreshToken', this.refreshToken)
			if (this.staffInfo) {
				uni.setStorageSync('staffInfo', JSON.stringify(this.staffInfo))
			}
		},

		logout() {
			this.token = ''
			this.refreshToken = ''
			this.staffInfo = null
			this.mustChangePassword = false
			uni.clearStorageSync()
		},

		// 从本地存储恢复店员信息
		restoreStaffInfo() {
			const saved = uni.getStorageSync('staffInfo')
			if (saved) {
				try {
					this.staffInfo = JSON.parse(saved)
				} catch {
					this.staffInfo = null
				}
			}
		},
	},
})
