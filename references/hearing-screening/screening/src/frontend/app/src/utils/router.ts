// src/frontend/app/src/utils/router.ts
// survey 流程状态路由判定（纯函数，入参为平面对象，可单测）
// 调用方（App.vue/home.vue）据返回值 uni.reLaunch；返回 null 表示停留在当前页

// survey 页面路由常量
export const ROUTE = {
  HOME: '/pages/home/home',
  LOGIN: '/pages/login/login',
  CHECKIN: '/pages/survey/checkin',
  CONSENT: '/pages/survey/consent',
  POLICY: '/pages/survey/policy',
  SURVEY: '/pages/survey/survey',
  RESULT_GOOD: '/pages/survey/result-good',
  RESULT_DOCTOR: '/pages/survey/result-doctor',
  VERIFICATION: '/pages/survey/verification',
} as const

// 路由判定入参（由调用方从 user/survey store 组装）
export interface SurveyRouteState {
  loggedIn: boolean
  activityCode: string
  subjectId: number
  consented: boolean
  submitted: boolean
  nextRoute: string
  // 本活动是否配置问卷；false 时签到后跳过作答页（活动-问卷解耦，计划 203834）
  // 可选：未传时按 true 处理，保持既有调用方行为不变
  hasQuestionnaire?: boolean
}

// 结果页去向映射：nextRoute='doctor' → 移步检测室页，其余（含空串）→ 筛查完成页
// 唯一口径，survey.vue 提交后分流 / consent.vue 同意后分流 / routeBySurveyState 三处共用
// （禁复制三元表达式，GLOBAL 代码复用红线）
export function resultRoute(nextRoute: string): string {
  // 仅 doctor 走检测室引导页，其余一律良好结果页（与后端 mapNextRoute 兜底 good 同口径）
  return nextRoute === 'doctor' ? ROUTE.RESULT_DOCTOR : ROUTE.RESULT_GOOD
}

// mp-weixin 在启动期/连续导航窗口内发起 reLaunch 偶发 "reLaunch:fail timeout"，
// 表现为路由已切换但 webview 未渲染（白屏、刷新才展示——203834 任务 0002 同源现象，942720 复现于知情同意页）。
// 分流跳转统一走本函数收口：失败后退避重试（同 url 重发即等价于"手动刷新"），最多重试 2 次。
export function reLaunchWithRetry(url: string, attempt: number = 0) {
  uni.reLaunch({
    url,
    fail: () => {
      // 启动期导航锁未释放会 fail timeout：退避后同 url 重发，第二次退避加倍
      if (attempt < 2) {
        setTimeout(() => reLaunchWithRetry(url, attempt + 1), 300 * (attempt + 1))
      }
    },
  })
}

// 据 survey 状态返回「该用户此刻应处的页面」path，null=停留当前页
// 判定序：未登录→login；无 activityCode→home；已提交未同意→consent；已提交已同意→结果页(nextRoute)；已签到→survey；仅 activityCode→checkin
// 注意：本函数只做状态→页面的映射，**是否强制跳转由调用方决定**。
// home.vue 的 onShow 只在「已提交但欠同意」时才强制跳，已同意态不再自动弹回结果页
// （否则用户从结果页点「完成」回首页会被立刻弹回，形成困在结果页的死循环）。
export function routeBySurveyState(s: SurveyRouteState): string | null {
  // 未登录优先（survey 端点全强制 JWT）
  if (!s.loggedIn) return ROUTE.LOGIN
  // 无入场凭证 → 回首页
  if (!s.activityCode) return ROUTE.HOME
  // 已提交 → 检查同意状态，未同意先去 consent，已同意去结果页
  if (s.submitted) {
    if (!s.consented) return ROUTE.CONSENT
    return resultRoute(s.nextRoute)
  }
  // 已签到但本活动无问卷 → 无卷可答：未同意先去 consent，已同意直达检测室
  // （owner 决策：无问卷即无评分，不做分流判定，统一走检测路径）
  if (s.subjectId && s.hasQuestionnaire === false) {
    return s.consented ? ROUTE.RESULT_DOCTOR : ROUTE.CONSENT
  }
  // 已签到 → 作答页（同意延迟到问卷后）
  if (s.subjectId) return ROUTE.SURVEY
  // 仅有 activityCode → 签到页
  return ROUTE.CHECKIN
}
