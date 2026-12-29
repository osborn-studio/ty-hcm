// 招聘原型只需要 React 与 Tailwind，关闭开发环境的自动更新连接。
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import {defineConfig} from 'vite';

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {hmr: false, host: '127.0.0.1'},
});
