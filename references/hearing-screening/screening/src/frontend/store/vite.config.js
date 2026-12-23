import { defineConfig } from 'vite'
import uni from '@dcloudio/vite-plugin-uni'
import path from 'path'

function resolve(dir) {
	return path.join(__dirname, dir)
}

// 门店端 H5 应用 Vite 配置
export default defineConfig({
	base: '/store/',
	plugins: [uni.default()],
	server: {
		host: '0.0.0.0',
		port: 5174,
		proxy: {
			// 管理端 REST API（核销/门店/医生等）
			'/admin': {
				target: 'http://localhost:7788',
				changeOrigin: true,
			},
			// 认证 API
			'/api': {
				target: 'http://localhost:7788',
				changeOrigin: true,
			},
		},
	},
	resolve: {
		alias: {
			'@': resolve('src'),
			'@i': resolve('src/api'),
			'@c': resolve('src/components'),
			'@s': resolve('src/stores'),
		},
	},
})
