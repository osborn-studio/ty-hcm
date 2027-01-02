// 只补一项设置：失败时留一张截图。其余仍由测试文件和命令行决定。
export default { testDir: process.env.CHECK_TESTS, use: { screenshot: 'only-on-failure' } };
