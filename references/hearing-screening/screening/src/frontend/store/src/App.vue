<script setup>
import { onLaunch, onShow, onHide } from '@dcloudio/uni-app'

onLaunch(() => {
	console.log('门店核销系统启动')
})

onShow(() => {
	console.log('App Show')
})

onHide(() => {
	console.log('App Hide')
})
</script>

<style>
/* 全局样式 */
page {
	background-color: #f8f9fb;
	font-family: 'PingFang SC', 'Microsoft YaHei', sans-serif;
}

/* Toast 居中 */
uni-toast {
	display: flex;
	justify-content: center;
	align-items: center;
}
</style>
