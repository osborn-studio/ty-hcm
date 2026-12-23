import { defineConfig } from 'vitest/config'

// 仅测试 utils 纯函数（不引入 uni mock），environment=node
// 与 mp-weixin 构建隔离：include 只收 src/utils/**/*.test.ts
export default defineConfig({
  test: {
    environment: 'node',
    include: ['src/utils/**/*.test.ts'],
  },
})
