import { defineConfig } from '@vben/vite-config';

export default defineConfig(async () => {
  return {
    application: {},
    vite: {
      preview: { host: '127.0.0.1', strictPort: true },
      resolve: { dedupe: ['vue', 'vue-router'] },
      server: {
        host: '127.0.0.1',
        proxy: {
          '/admin/v1': {
            changeOrigin: true,
            target: 'http://127.0.0.1:7788',
          },
        },
        strictPort: true,
      },
    },
  };
});
