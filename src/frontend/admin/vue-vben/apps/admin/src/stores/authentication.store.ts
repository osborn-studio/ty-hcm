import type { Recordable, UserInfo } from '@vben/types';

import { ref } from 'vue';

import { DEFAULT_HOME_PATH, LOGIN_PATH } from '@vben/constants';
import { preferences } from '@vben/preferences';
import { resetAllStores, useAccessStore, useUserStore } from '@vben/stores';

import { notification } from 'ant-design-vue';
import { defineStore } from 'pinia';

import {
  fetchMyPermissionCode,
  fetchNavigation,
  fetchUserProfile,
  loginMutation,
  logoutMutation,
  refreshTokenMutation,
} from '#/api/composables';
// 旧登录和新登录要分别处理，不能走带自动续期的公共请求。
import { revokeSession, sessionOwner } from '#/api/composables/feishu';
import { $t } from '#/locales';
import { queryClient } from '#/plugins/vue-query';
import { resetRoutes, router } from '#/router';
import {
  entryHome,
  loadGrantedRoutes,
  permissionCodes,
} from '#/router/access-policy';

import { bookEpoch } from './book-epoch';
import { holdAuto, releaseAuto } from './feishu/auto-login';
import { FEISHU_PATH } from './feishu/landing';
import { FeishuStop, limitText } from './feishu/notice';
import { isFeishuPhone } from './feishu/phone';
import { encryptPassword } from './password';

type RefreshTokenFunc = () => Promise<string> | string;

// 口令登录、飞书登录和续期返回的令牌，写法相同。
interface TokenReply {
  access_token?: string; // 访问令牌
  expires_in?: number | string; // 访问令牌有效秒数
  refresh_expires_in?: number | string; // 续期令牌有效秒数
  refresh_token?: string; // 续期令牌
}

// 飞书登录成功后的去向。
interface FeishuEntry {
  bound?: boolean; // 刚在绑定页完成绑定
  target?: string; // 登录后要回到的页面，已核对过站内名单
}

const ACCESS_TOKEN_REFRESH_INTERVAL = 90 * 60 * 1000; // 1.5 小时
const REFRESH_TOKEN_REFRESH_INTERVAL = 12 * 60 * 60 * 1000; // 12 小时

let refreshTimer: null | ReturnType<typeof setTimeout> = null;
let refreshCallback: null | RefreshTokenFunc = null;

const RENEW_AHEAD = 30 * 1000; // 访问令牌剩余不足半分钟时，先续期再用飞书登录

let isReauthenticating = false;

/** 服务器给的有效秒数换成到期时间，没有给时用默认时长。 */
function deadline(seconds: unknown, fallback: number) {
  const value = Number(seconds);
  const valid = Number.isFinite(value) && value > 0;
  return Date.now() + (valid ? Math.floor(value * 1000) : fallback);
}

/** 在服务器上退出一个登录。失败不影响后面的步骤，日志不含令牌。 */
async function dropSession(token: string) {
  try {
    await revokeSession(token);
  } catch {
    console.warn('[飞书登录] 服务器没有确认退出旧登录');
  }
}

/** 两个令牌是不是同一个人。查不出时按不是处理。 */
async function samePerson(one: string, two: string) {
  try {
    const [left, right] = await Promise.all([
      sessionOwner(one),
      sessionOwner(two),
    ]);
    return left !== undefined && left === right;
  } catch {
    console.warn('[飞书登录] 没有查出当前登录是谁');
    return false;
  }
}

/**
 * 认证状态管理
 */
export const useAuthStore = defineStore('auth', () => {
  const accessStore = useAccessStore();
  const userStore = useUserStore();

  const loginLoading = ref(false);

  /**
   * 异步处理登录操作
   * Asynchronously handle the login process
   * @param params 登录表单数据
   * @param onSuccess
   */
  async function authLogin(
    params: Recordable<any>,
    onSuccess?: () => Promise<void> | void,
  ): Promise<{ userInfo: null | UserInfo } | null> {
    try {
      loginLoading.value = true;
      const reply = await signIn(params);
      const userInfo = await acceptTokens(reply, onSuccess);
      // 本人这次选了口令，登录失效后也由本人再选。
      holdAuto();
      return { userInfo };
    } catch (error) {
      await _doLogout();
      showLoginError(error);
      return null;
    } finally {
      loginLoading.value = false;
    }
  }

  /** 提交账号和加密后的口令。 */
  async function signIn(params: Recordable<any>) {
    const reply = await loginMutation.execute({
      username: params.username,
      password: encryptPassword(params.password),
      grant_type: 'password',
    });
    return reply as TokenReply;
  }

  /** 说明登录失败的原因。受限时写明要等多久，其他沿用服务器的文字。 */
  function showLoginError(error: unknown) {
    // request() 方法可能抛出 Error 实例或纯响应数据对象（含 message 字段）
    const message =
      error instanceof Error
        ? error.message
        : (error as any)?.message || $t('authentication.loginFailedDesc');
    notification.error({
      message: $t('authentication.loginFailed'),
      description: limitText(error) ?? message,
    });
  }

  /** 写入新登录的令牌，并开始定时续期。 */
  function keepTokens(reply: TokenReply) {
    bookEpoch.login();
    accessStore.setAccessToken(reply.access_token ?? null);
    accessStore.setAccessTokenExpireTime(
      deadline(reply.expires_in, ACCESS_TOKEN_REFRESH_INTERVAL),
    );
    if (!reply.refresh_token) return;
    // 有续期令牌才需要定时续期。
    accessStore.setRefreshToken(reply.refresh_token);
    accessStore.setRefreshTokenExpireTime(
      deadline(reply.refresh_expires_in, REFRESH_TOKEN_REFRESH_INTERVAL),
    );
    startRefreshTimer();
  }

  /** 读取本人资料和权限码。 */
  async function loadMember() {
    const [userInfo, grants] = await Promise.all([
      fetchUserInfo(),
      fetchAccessCodes(),
    ]);
    if (!userInfo) throw new Error($t('authentication.loginFailedDesc'));
    userStore.setUserInfo(userInfo);
    accessStore.setAccessCodes(permissionCodes(grants));
    return userInfo;
  }

  /**
   * 登录成功后的公共步骤，口令和飞书共用。
   * @param reply 服务器返回的令牌
   * @param onSuccess 进入页面的方式，不给时进首页
   */
  async function acceptTokens(
    reply: TokenReply,
    onSuccess?: () => Promise<void> | void,
  ): Promise<null | UserInfo> {
    if (!reply.access_token) return null;
    keepTokens(reply);
    // 专用会话没有普通成员身份，不读取成员资料、权限码或账套。
    const home = await dedicatedHome();
    if (home) {
      accessStore.setLoginExpired(false);
      await router.replace(home);
      return null;
    }
    const userInfo = await loadMember();
    await proceed(userInfo, onSuccess);
    welcome(userInfo);
    return userInfo;
  }

  /** 首页地址。飞书手机里先到哪一页要看菜单，菜单还没下发时由路由守卫决定。 */
  function homeOf(homePath?: string) {
    if (isFeishuPhone() && !accessStore.isAccessChecked)
      return DEFAULT_HOME_PATH;
    return homePath || DEFAULT_HOME_PATH;
  }

  /** 进入页面。弹窗里重新登录时留在原页面。 */
  async function proceed(
    userInfo: UserInfo,
    onSuccess?: () => Promise<void> | void,
  ) {
    if (accessStore.loginExpired) accessStore.setLoginExpired(false);
    else if (onSuccess) await onSuccess();
    else await router.push(homeOf(userInfo.homePath));
  }

  /** 登录成功的提示。 */
  function welcome(userInfo: UserInfo) {
    if (!userInfo.realname) return;
    notification.success({
      description: `${$t('authentication.loginSuccessDesc')}:${userInfo.realname}`,
      duration: 3,
      message: $t('authentication.loginSuccess'),
    });
  }

  /** 进入要回到的页面，没有时进首页。不留下飞书处理页的历史。 */
  async function openPage(target?: string) {
    await router.replace(target || homeOf(userStore.userInfo?.homePath));
  }

  /**
   * 使用飞书登录得到的令牌。
   * 同一个人刚绑定完时沿用原令牌，不影响其他标签页；换人时先退出旧的。
   */
  async function enterFeishu(reply: TokenReply, entry: FeishuEntry) {
    const next = reply.access_token;
    if (!next) throw new FeishuStop('SIGN_IN_FAILED');
    const old = accessStore.accessToken;
    releaseAuto();
    if (old && entry.bound && (await samePerson(old, next))) {
      await dropSession(next);
      return openPage(entry.target);
    }
    if (old) {
      await dropSession(old);
      // 会话标记不删除，由新登录直接覆盖，其他标签页看不到没有登录的空档。
      bookEpoch.history().clear();
      clearSession();
    }
    await finishFeishu(reply, entry.target);
  }

  /** 走公共步骤进入系统。没有完成时撤回，由飞书处理页说明。 */
  async function finishFeishu(reply: TokenReply, target?: string) {
    try {
      await acceptTokens(reply, () => openPage(target));
    } catch {
      console.error('[飞书登录] 已确认身份，但没有进入系统');
      await _doLogout();
      throw new FeishuStop('SIGN_IN_FAILED');
    }
  }

  /** 服务器已经收回登录时，只清理本地。改密码后绑定还在，飞书里可以马上再登录。 */
  async function leaveRevoked() {
    await _doLogout(false);
  }

  /** 本人解绑后，服务器已经收回飞书登录，这里只清理本地。 */
  async function leaveFeishu() {
    holdAuto();
    await leaveRevoked();
  }

  /**
   * 用户登出
   * @param redirect 是否重定向到登录页
   */
  async function logout(redirect: boolean = true) {
    // 主动退出后停在登录页，不自动再用飞书登录。
    holdAuto();
    try {
      if (accessStore.accessToken !== null && accessStore.accessToken !== '') {
        await logoutMutation.execute(undefined);
      }
    } catch {
      // 忽略错误
    }

    await _doLogout(redirect);
  }

  /**
   * 执行登出操作
   * @param redirect 是否重定向到登录页
   */
  async function _doLogout(redirect: boolean = true) {
    if (!bookEpoch.current() || bookEpoch.capture()?.pending) return;
    bookEpoch.logout();
    clearSession();

    // 登录页和飞书处理页自己决定下一步，不跳转。
    const { fullPath, path } = router.currentRoute.value;
    if (path === LOGIN_PATH || path === FEISHU_PATH) return;

    // 回登录页带上当前路由地址
    await router.replace({
      path: LOGIN_PATH,
      query: redirect ? { redirect: encodeURIComponent(fullPath) } : {},
    });
  }

  /** 清掉本地的登录状态。不请求服务器，不跳转，会话标记由调用方处理。 */
  function clearSession() {
    // 停止定时刷新
    _stopRefreshTimer();

    // 解除旧账号动态注册的路由，再清空状态。
    resetRoutes();
    resetAllStores();

    // resetAllStores 可能从持久化中恢复 token，必须再次清除
    accessStore.setAccessToken(null);
    accessStore.setRefreshToken(null);
    accessStore.setLoginExpired(false);

    // 清除 queryClient 缓存，防止登出期间被缓存污染的查询结果
    // （如 getMe 因 401 返回 null 被 fetchQuery 缓存）导致重新登录时命中脏数据
    queryClient.clear();

    loginLoading.value = false;
  }

  /**
   * 刷新访问令牌
   */
  async function refreshToken(): Promise<string> {
    return bookEpoch.run(renewSession).catch(() => '');
  }

  /** 换成新令牌并通知其他标签页。原页已过期时不写入。 */
  async function rotateTokens(sent: ReturnType<typeof bookEpoch.capture>) {
    const reply = (await refreshTokenMutation.execute(
      accessStore.refreshToken ?? '',
    )) as TokenReply;
    if (!bookEpoch.current(sent)) return '';
    accessStore.setAccessTokenExpireTime(
      deadline(reply.expires_in, ACCESS_TOKEN_REFRESH_INTERVAL),
    );
    accessStore.setRefreshTokenExpireTime(
      deadline(reply.refresh_expires_in, REFRESH_TOKEN_REFRESH_INTERVAL),
    );
    // 先落盘再换代，其他标签页读到的就是新令牌。
    accessStore.setAccessToken(reply.access_token ?? null);
    accessStore.setRefreshToken(reply.refresh_token ?? null);
    accessStore.$persist();
    bookEpoch.rotate();
    return reply.access_token ?? '';
  }

  /**
   * 飞书登录前，把快到期的令牌先续上，服务器才能认出还是同一个人。
   * 连不上时保留原状，由后面的登录结果决定。
   */
  async function renewIfStale() {
    const left = (accessStore.accessTokenExpireTime ?? 0) - Date.now();
    if (!accessStore.accessToken || !accessStore.refreshToken) return;
    if (left > RENEW_AHEAD) return;
    try {
      await bookEpoch.run(() => rotateTokens(bookEpoch.capture()));
    } catch {
      console.warn('[飞书登录] 登录前没有续上原令牌');
    }
  }

  // 串行更新登录仓库，原页已过期时不写入、不登出。
  async function renewSession(): Promise<string> {
    const sent = bookEpoch.capture();
    if (!accessStore.refreshToken) {
      await reauthenticate();
      return '';
    }

    try {
      return await rotateTokens(sent);
    } catch {
      if (!bookEpoch.current(sent)) return '';
      console.error('刷新 access token 失败');
      await reauthenticate();
      return '';
    }
  }

  /**
   * 重新认证
   */
  async function reauthenticate(): Promise<void> {
    if (
      isReauthenticating ||
      !bookEpoch.current() ||
      bookEpoch.capture()?.pending
    ) {
      return;
    }
    isReauthenticating = true;

    try {
      console.warn('Access token or refresh token is invalid or expired.');

      // 停止定时刷新并清理回调，防止继续触发刷新请求
      _stopRefreshTimer();

      accessStore.setAccessToken(null);
      accessStore.setRefreshToken(null);
      accessStore.setIsAccessChecked(false);
      accessStore.setAccessCodes([]);

      if (
        preferences.app.loginExpiredMode === 'modal' &&
        accessStore.isAccessChecked
      ) {
        accessStore.setLoginExpired(true);
      } else {
        // 非 modal 模式直接清理并跳转登录页
        // 注意：不调用 logout()，因为 logout() 会调后端 logout API，
        // 但此时 token 已过期，后端会返回 401 又触发一轮拦截器循环
        await _doLogout();
      }
    } finally {
      isReauthenticating = false;
    }
  }

  /**
   * 拉取用户信息
   */
  async function fetchUserInfo() {
    const sent = bookEpoch.capture();
    try {
      return (await fetchUserProfile()) as unknown as UserInfo;
    } catch {
      if (!bookEpoch.current(sent)) return null;
      console.error('fetchUserInfo failed:');
      await _doLogout();
      return null;
    }
  }

  /**
   * 获取用户权限码
   */
  async function fetchAccessCodes() {
    return await fetchMyPermissionCode();
  }

  /**
   * 启动定时刷新
   * @param cb 刷新回调函数
   */
  function _startRefreshTimer(cb?: RefreshTokenFunc): void {
    _stopRefreshTimer();

    if (cb) refreshCallback = cb;
    if (!refreshCallback) return;

    const SAFETY_BUFFER_MS = 5 * 60 * 1000; // 在 access 到期前 5 分钟开始刷新
    const MIN_INTERVAL_MS = 3 * 1000; // 最小 3s（避免立即重试风暴）
    const MAX_INTERVAL_MS = ACCESS_TOKEN_REFRESH_INTERVAL; // 上限

    const computeNextInterval = (): number => {
      const now = Date.now();

      const accessExpire = accessStore.accessTokenExpireTime ?? 0;
      const refreshExpire = accessStore.refreshTokenExpireTime ?? 0;

      // 如果 refresh token 已过期或快到期，优先走 reauthenticate（尽快处理）
      const refreshRemaining = refreshExpire - now;
      if (refreshExpire && refreshRemaining <= SAFETY_BUFFER_MS) {
        // 让 schedule 触发短延迟以处理 reauthenticate（或直接 reauthenticate）
        return MIN_INTERVAL_MS;
      }

      // 基于 access token 计算下一次刷新
      const accessRemaining = accessExpire - now;
      if (!accessExpire || accessRemaining <= 0) {
        // access 已过期或缺失 -> 立刻重认证
        return MIN_INTERVAL_MS;
      }

      // 如果 access 在安全缓冲内 (<= SAFETY_BUFFER_MS)，尽快刷新
      if (accessRemaining <= SAFETY_BUFFER_MS) {
        return MIN_INTERVAL_MS;
      }

      // 否则，选择在剩余时间的某个比例处触发（例如剩余时间去掉缓冲后 80% 的时间）
      return Math.floor(
        Math.max(
          MIN_INTERVAL_MS,
          Math.min(MAX_INTERVAL_MS, (accessRemaining - SAFETY_BUFFER_MS) * 0.8),
        ),
      );
    };

    const schedule = async () => {
      try {
        if (!bookEpoch.current() || bookEpoch.capture()?.pending) return;
        // 在每次触发前再做两个检查：
        // 1) 是否还有 refresh token（没有则 reauthenticate）
        // 2) 如果 refresh token 快过期，直接 reauthenticate
        const now = Date.now();
        const refreshExpire = accessStore.refreshTokenExpireTime ?? 0;
        if (!accessStore.refreshToken) {
          await reauthenticate();
          return;
        }
        if (refreshExpire && refreshExpire - now <= SAFETY_BUFFER_MS) {
          // refresh token 在缓冲期内或过期 -> 重新认证处理
          await reauthenticate();
          return;
        }

        // 尝试刷新 access token
        await refreshCallback?.();
      } catch {
        console.error('refreshToken 定时刷新失败');
        // refresh 失败后，refreshToken() 内通常会调用 reauthenticate()
      } finally {
        if (refreshCallback) {
          const next = computeNextInterval();
          refreshTimer = globalThis.setTimeout(schedule, next);
        }
      }
    };

    // 首次 schedule（基于当前 access 到期时间）
    refreshTimer = globalThis.setTimeout(schedule, computeNextInterval());
  }

  /**
   * 停止定时器
   */
  function _stopRefreshTimer(): void {
    if (refreshTimer !== null) {
      globalThis.clearTimeout(refreshTimer);
      refreshTimer = null;
      // 清除回调，防止后续意外触发
      refreshCallback = null;
    }
  }

  function startRefreshTimer() {
    _startRefreshTimer(refreshToken);
  }

  // 登录和整页刷新都从服务端核对专用入口，不依赖本地标记。
  async function dedicatedHome() {
    const home = entryHome(await loadGrantedRoutes(fetchNavigation));
    if (home) {
      userStore.setUserInfo(null);
      accessStore.setAccessCodes([]);
    }
    return home;
  }

  /** 首次访问补齐用户信息，后续复用同一会话的权限码。 */
  async function getUserPermissionCodes() {
    if (userStore.userInfo === null || accessStore.accessCodes === null) {
      if (await dedicatedHome()) {
        if (accessStore.refreshToken) startRefreshTimer();
        return accessStore.accessCodes;
      }
      const [userInfo, grants] = await Promise.all([
        fetchUserInfo(),
        fetchAccessCodes(),
      ]);
      if (!userInfo || !grants) return false;

      userStore.setUserInfo(userInfo);
      accessStore.setAccessCodes(permissionCodes(grants));
    }

    if (accessStore.refreshToken) startRefreshTimer();
    return accessStore.accessCodes;
  }

  function $reset() {
    loginLoading.value = false;
    _stopRefreshTimer();
  }

  return {
    $reset,
    authLogin,
    enterFeishu,
    fetchUserInfo,
    fetchAccessCodes,
    leaveFeishu,
    leaveRevoked,
    loginLoading,
    logout,
    refreshToken,
    reauthenticate,
    renewIfStale,
    startRefreshTimer,
    getUserPermissionCodes,
  };
});
