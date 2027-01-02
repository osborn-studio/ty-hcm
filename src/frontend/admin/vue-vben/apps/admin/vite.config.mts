import process from 'node:process';

import { defineConfig } from '@vben/vite-config';

export default defineConfig(async () => {
  return {
    application: {},
    vite: {
      // 整合预览使用独立构建目录，保留 0003 静态资源。
      build: process.env.PLAT_PREVIEW_DIR
        ? { emptyOutDir: false, outDir: process.env.PLAT_PREVIEW_DIR }
        : {},
      preview: { host: '127.0.0.1', strictPort: true },
      resolve: { dedupe: ['vue', 'vue-router'] },
      server: {
        host: '127.0.0.1',
        proxy: {
          '/admin/v1': {
            changeOrigin: true,
            target: `http://127.0.0.1:${process.env.PLAT_DIRECTORY_PORT ?? '7788'}`,
          },
          // 命令行和 MCP 用的地址，与部署时的网页服务一样转给后端。
          '/agent/v1': {
            changeOrigin: true,
            target: `http://127.0.0.1:${process.env.PLAT_DIRECTORY_PORT ?? '7788'}`,
          },
        },
        strictPort: true,
      },
    },
  };
});
