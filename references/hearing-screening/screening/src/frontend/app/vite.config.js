import {
	defineConfig
} from 'vite'
import uni from '@dcloudio/vite-plugin-uni'
import path from 'path'
import tailwindcss from '@tailwindcss/vite'

function resolve(dir) {
	return path.join(__dirname, dir);
}

// https://vitejs.dev/config/
export default defineConfig({
	base: './',
	plugins: [
		uni.default(),
		tailwindcss(),
	],
	server: {
		proxy: {
			'/api': {
				target: 'http://localhost:7790',
				changeOrigin: true,
				// 后端路由本身包含 /api/v1，不需要 rewrite
			},
		},
	},
	configureWebpack: {
		resolve: {
			alias: {
				"@": resolve("src"),
				"@i": resolve("src/api"),
				"@c": resolve("src/components"),
				"@a": resolve("src/assets"),
				"@s": resolve("src/styles"),
				"@u": resolve("src/utils"),
				"@v": resolve("src/pages"),
			},
		},
	}
})
