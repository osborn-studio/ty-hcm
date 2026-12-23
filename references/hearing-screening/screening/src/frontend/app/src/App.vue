<script>
import { useSurveyStore } from '@/stores/survey'
import { extractLaunchActivityCode, isScanEntryScene } from '@/utils/scan'

// 解析启动参数中的扫码入场活动码：命中则持久化（跨 login 重定向恢复，RR-F04）
// 并置一次性入场标志，交由 home.onShow 做全量分流（已提交直达结果页，计划 942720）
// hotShow=true（App.onShow）时做重放防护：热启动会重放上次启动参数（开发者工具
// 编译参数尤甚），仅「扫码族场景」或「活动码变化」才视为新入场——否则普通回前台
// 后回到首页会被重复分流弹跳，reLaunch 连发正是 fail timeout/白屏诱因（942720 加固）
function applyEntryOptions(options, hotShow) {
	const code = extractLaunchActivityCode(options)
	// 未命中活动码（普通启动/回前台）不动任何状态
	if (!code) return
	// 热启动重放防护：非扫码族场景且活动码未变 → 视为参数重放，忽略
	const store = useSurveyStore()
	if (hotShow && !isScanEntryScene(options?.scene) && code === store.activityCode) return
	store.setActivityCode(code)
	store.markEntryPending()
}

export default {
	onLaunch: function (options) {
		console.log('App Launch', JSON.stringify(options))
		// 冷启动扫码入场（PRD §4.1）
		applyEntryOptions(options, false)
		// 版本更新管理：新版本下载完成后弹窗提示，确认即重启应用
		// （微信原生只静默下载、下次冷启动才生效且无提示，必须自行接入才有即时更新体验）
		// #ifdef MP-WEIXIN
		if (typeof wx !== 'undefined' && wx.getUpdateManager) {
			const updateManager = wx.getUpdateManager()
			updateManager.onUpdateReady(() => {
				uni.showModal({
					title: '更新提示',
					content: '新版本已经准备好，是否重启应用？',
					success: (res) => {
						if (res.confirm) {
							updateManager.applyUpdate()
						}
					},
				})
			})
			updateManager.onUpdateFailed(() => {
				uni.showModal({
					title: '更新提示',
					content: '新版本下载失败，请删除当前小程序后重新搜索打开',
					showCancel: false,
				})
			})
		}
		// #endif
		// 显式开启右上角菜单的「转发给朋友」「分享到朋友圈」入口
		// #ifdef MP-WEIXIN
		if (uni.showShareMenu) {
			uni.showShareMenu({
				withShareTicket: false,
				menus: ['shareAppMessage', 'shareTimeline'],
			})
		}
		// #endif
	},
	onShow: function (options) {
		console.log('App Show')
		// 热启动扫码入场：小程序未被杀时重新扫码走 onShow 携带新参数，
		// 此前被忽略导致「退出后重新扫码」不刷新入场凭证（计划 942720 断点修复）
		applyEntryOptions(options, true)
	},
	onHide: function () {
		console.log('App Hide')
	}
}
</script>

<style>
/* 全局 box-sizing: border-box — 防止小程序中 padding 撑破布局 */
view, text, image, scroll-view, button, input, textarea {
	box-sizing: border-box;
}
</style>
