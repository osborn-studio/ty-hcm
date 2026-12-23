// e2e-350281.mjs — 计划 350281（首页门店入口注释隐藏）真小程序 E2E
// 运行前提：微信开发者工具已安装且已登录、设置→安全设置→服务端口已开启
// 运行方式：node e2e/e2e-350281.mjs（需先 pnpm dev:mp-weixin 产出 dist/dev/mp-weixin）
import uniAutomator from '@dcloudio/uni-automator'

// @dcloudio/uni-automator 为 CJS 包，Automator 类的导出位置因打包形态而异，显式解析
const AutomatorClass = uniAutomator.Automator || uniAutomator.default?.Automator
const automator = new AutomatorClass()
import { fileURLToPath } from 'node:url'
import path from 'node:path'
import fs from 'node:fs'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const appRoot = path.resolve(__dirname, '..') // src/frontend/app（automator 自动发现 dist/dev/mp-weixin）
const shotDir = path.resolve(__dirname, '../../docs/testing/e2e-350281-shots')
fs.mkdirSync(shotDir, { recursive: true })

// 断言计数
let pass = 0
let fail = 0
const failures = []

/** 单条断言：记录并通过/失败清单，不中断后续用例 */
function check(name, cond, detail = '') {
  if (cond) {
    pass++
    console.log(`  PASS ${name}`)
  } else {
    fail++
    failures.push(name + (detail ? ` (${detail})` : ''))
    console.log(`  FAIL ${name} ${detail}`)
  }
}

/** 元素存在性断言 */
async function assertEl(page, selector, shouldExist, label) {
  const el = await page.$(selector)
  check(label, shouldExist ? !!el : !el, shouldExist ? '期望存在' : '期望不存在')
}

/** 文本断言（元素存在时取 text） */
async function assertText(page, selector, expected, label) {
  const el = await page.$(selector)
  if (!el) {
    check(label, false, `元素 ${selector} 不存在`)
    return
  }
  const t = (await el.text() || '').trim()
  check(label, t === expected, `实际="${t}" 期望="${expected}"`)
}

const miniProgram = await automator.launch({
  platform: 'mp-weixin',
  projectPath: appRoot,
  cliPath: 'C:\\Program Files (x86)\\Tencent\\微信web开发者工具\\cli.bat',
  port: 9420,
  timeout: 120000,
  'mp-weixin': {
    cliPath: 'C:\\Program Files (x86)\\Tencent\\微信web开发者工具\\cli.bat',
  },
})
console.log('== automator 已连接开发者工具 ==')

try {
  // ============ 场景一：未登录态首页 ============
  console.log('== 场景一：未登录态 ==')
  // 先清 storage 保证未登录起点
  await miniProgram.evaluate(() => { uni.clearStorageSync() })
  let page = await miniProgram.reLaunch('/pages/home/home')
  await page.waitFor(800)

  await assertText(page, '.home-banner__title', '听力健康服务', '未登录 banner 标题=听力健康服务')
  await assertText(page, '.home-banner__desc', '', '未登录 banner 副标题已隐藏（空文案）[隐藏点①]')
  await assertEl(page, '.home-scan-inline-btn--activity', true, '扫活动码按钮保留')
  await assertEl(page, '.home-scan-inline-btn--store', false, '扫门店码按钮已隐藏 [隐藏点②]')
  await assertEl(page, '.home-entries', false, '功能入口区（核销码/优惠券/预约）已隐藏 [隐藏点③]')
  await assertEl(page, '.home-entry-card', false, '入口卡片类不再渲染 [隐藏点③]')
  await assertEl(page, '.home-store-card', false, '归属门店卡片已隐藏 [隐藏点④]')
  await assertEl(page, '.home-login-bar', true, '未登录提示条保留')
  await assertEl(page, '.home-logout-btn', false, '退出登录按钮未登录态不渲染')
  await miniProgram.screenshot({ path: path.join(shotDir, '01-logged-out-home.png') })

  // ============ 场景二：已登录态首页（注入 storage 模拟） ============
  console.log('== 场景二：已登录态 ==')
  await miniProgram.evaluate(() => {
    uni.setStorageSync('token', 'e2e-fake-token')
    uni.setStorageSync('userInfo', { name: 'E2E用户', phone: '', avatar: '' })
  })
  page = await miniProgram.reLaunch('/pages/home/home')
  await page.waitFor(800)

  await assertText(page, '.home-banner__title', '欢迎回来', '已登录 banner 标题=欢迎回来')
  await assertText(page, '.home-banner__desc', 'E2E用户', '已登录 banner 副标题=用户名（保留 displayName 口径）')
  await assertEl(page, '.home-scan-inline-btn--store', false, '已登录态扫门店码仍隐藏 [隐藏点②]')
  await assertEl(page, '.home-entries', false, '已登录态功能入口仍隐藏 [隐藏点③]')
  await assertEl(page, '.home-store-card', false, '已登录态归属门店仍隐藏 [隐藏点④]')
  await assertEl(page, '.home-login-bar', false, '已登录提示条不渲染')
  await assertEl(page, '.home-logout-btn', true, '退出登录按钮渲染')
  await miniProgram.screenshot({ path: path.join(shotDir, '02-logged-in-home.png') })

  // ============ 场景三：回归——扫活动码入口可用（不真实扫码，仅验证绑定存在） ============
  console.log('== 场景三：回归检查 ==')
  const scanBtn = await page.$('.home-scan-inline-btn--activity')
  check('扫活动码按钮可触达（存在即绑定完好）', !!scanBtn)
  // 筛查记录卡片（归属门店隐藏后 home-card 仅剩记录卡片）
  const cards = await page.$$('.home-card')
  check('筛查记录卡片保留', cards.length >= 1)

  // ============ 清理 ============
  await miniProgram.evaluate(() => { uni.clearStorageSync() })
  console.log('== 已清理 storage ==')
} finally {
  await miniProgram.close()
}

console.log(`\n== 结果：${pass} pass / ${fail} fail ==`)
if (failures.length) {
  console.log('失败项：')
  failures.forEach((f) => console.log('  - ' + f))
  process.exit(1)
}
