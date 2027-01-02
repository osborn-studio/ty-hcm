// 飞书登录的过程。登录页、处理页和绑定页共用同一份状态，只在内存里，刷新后重新开始。
import type { CallbackLanding, EntryLanding } from './landing';
import type { FeishuNotice } from './notice';

import type {
  hcmservicev1_FeishuBeginReply as BeginReply,
  hcmservicev1_FeishuBindPage as BindPage,
  hcmservicev1_FeishuLoginReply as LoginReply,
} from '#/api/generated/hcm/admin/service/v1';

import { ref } from 'vue';

import { DEFAULT_HOME_PATH, LOGIN_PATH } from '@vben/constants';
import { useAccessStore } from '@vben/stores';

// 接口只在本文件里调用，页面只看状态。
import {
  feishuLogin,
  readFeishuApp,
  revokeSession,
  sessionOwner,
} from '#/api/composables/feishu';
import { router } from '#/router';
import { encryptPassword } from '#/stores/password';

import { stashVisit } from '../agent/visit';
import { useAuthStore } from '../authentication.store';
import { createProof, keepAttempt, takeAttempt } from './attempt';
import { releaseAuto, settleAuto, spendAuto } from './auto-login';
import { loadSdk, requestCode } from './client-code';
import { FEISHU_PATH } from './landing';
import { feishuNotice, FeishuStop } from './notice';

// 空闲、处理中、等本人绑定、没有完成但设备上还有别的登录。
type Phase = 'bind' | 'held' | 'idle' | 'working';

// 一次登录的去向。
interface Journey {
  auto?: boolean; // 系统自动发起
  bound?: boolean; // 来自绑定页
  target?: string; // 登录后要回到的页面
}

const phase = ref<Phase>('idle'); // 当前步骤
const page = ref<BindPage>(); // 绑定页内容，含一次性凭据，离开即清
const notice = ref<FeishuNotice>(); // 给本人看的说明
const busy = ref(false); // 正在提交绑定
let journey: Journey = {}; // 本次登录的去向
let turn = 0; // 每次开始或取消都加一，迟到的结果据此作废

/** 停掉当前过程并清掉绑定凭据。保留说明，供登录页显示。 */
function cancel() {
  turn += 1;
  phase.value = 'idle';
  page.value = undefined;
  busy.value = false;
}

/** 开始新的过程，返回本次的序号。 */
function begin(next: Journey) {
  cancel();
  journey = next;
  notice.value = undefined;
  phase.value = 'working';
  return turn;
}

/** 记录失败原因。只写原因码，不写服务器原文和登录内容。 */
function explain(error: unknown) {
  notice.value = feishuNotice(error);
  console.warn('[飞书登录] 没有完成', notice.value.reason);
}

/** 去登录页，保留要回到的页面，改用口令后仍能回去。 */
async function openLogin() {
  const { target } = journey;
  await router.replace({
    path: LOGIN_PATH,
    query: target ? { redirect: encodeURIComponent(target) } : {},
  });
}

/** 设备上的登录在服务器上还有没有效。只有明确回答已失效才算没有，连不上时仍让本人选。 */
async function stillSigned() {
  const { accessToken } = useAccessStore();
  if (!accessToken) return false;
  try {
    await sessionOwner(accessToken);
    return true;
  } catch (error) {
    console.warn('[飞书登录] 设备上的登录没有通过核对');
    return (error as { code?: unknown } | undefined)?.code !== 401;
  }
}

/** 没有完成。设备上还有登录时留在本页让本人选择，否则回登录页。 */
async function fail(error: unknown) {
  cancel();
  explain(error);
  const current = turn;
  const signed = await stillSigned();
  // 核对时本人可能已经改用口令。
  if (current !== turn) return;
  if (signed) {
    phase.value = 'held';
    return;
  }
  // 失效的登录先清掉，否则登录页会被带去首页。
  if (useAccessStore().accessToken) await useAuthStore().leaveRevoked();
  await openLogin();
}

/** 本人已经离开。服务器刚发的新登录没有人用，退掉。 */
async function discard(reply: LoginReply) {
  const token = reply.tokens?.access_token;
  if (!token) return;
  try {
    await revokeSession(token);
  } catch {
    console.warn('[飞书登录] 服务器没有确认退出作废的登录');
  }
}

/** 进入系统。返回 KEPT 时沿用原令牌，什么都不改。 */
async function enter(reply: LoginReply) {
  const { bound, target } = journey;
  if (reply.outcome === 'KEPT')
    await router.replace(target ?? DEFAULT_HOME_PATH);
  else if (reply.tokens)
    await useAuthStore().enterFeishu(reply.tokens, { bound, target });
  // 没有离开处理页，说明没有真正进入系统。
  if (router.currentRoute.value.path === FEISHU_PATH)
    throw new FeishuStop('SIGN_IN_FAILED');
}

/** 按服务器的结果走下一步。 */
async function settle(reply: LoginReply, current: number) {
  if (current !== turn) return discard(reply);
  if (reply.outcome === 'BIND_REQUIRED' && reply.bindPage) {
    page.value = reply.bindPage;
    phase.value = 'bind';
    return;
  }
  const auto = Boolean(journey.auto);
  await enter(reply);
  // 成功后才恢复自动登录的机会。
  settleAuto(auto);
  cancel();
}

/** 在飞书里走一次：取校验值、取登录码、登录。 */
async function askClient(appId: string) {
  // 客户端方式没有校验原文，两个字段都留空。
  const { state } = await feishuLogin.BeginFeishu({
    codeChallenge: undefined,
    mode: 'CLIENT',
  });
  const code = await requestCode(appId);
  return feishuLogin.LoginFeishu({ code, codeVerifier: undefined, state });
}

/** 登录码只有几分钟有效，过期时重取一次，再过期就停下。 */
async function signInClient(appId: string) {
  try {
    return await askClient(appId);
  } catch (error) {
    if (feishuNotice(error).reason !== 'FEISHU_CODE_EXPIRED') throw error;
    console.warn('[飞书登录] 登录码过期，重取一次');
    return askClient(appId);
  }
}

/** 在飞书里打开。确认已开启后才加载飞书脚本。 */
async function openEntry(entry: EntryLanding) {
  if (!entry.auto) {
    // 本人主动打开，恢复自动登录；成功之前不再自动重试。
    releaseAuto();
    spendAuto();
  }
  const appId = await readFeishuApp();
  if (!appId) throw new FeishuStop('FEISHU_DISABLED');
  await useAuthStore().renewIfStale();
  await loadSdk();
  return signInClient(appId);
}

/** 浏览器授权回来。校验值不是本标签页发出的，就不发请求。 */
async function finishBrowser(landing: CallbackLanding) {
  const attempt = takeAttempt(landing.state);
  journey.target = attempt?.target;
  if (landing.denied) throw new FeishuStop('CANCELLED');
  if (!attempt || !landing.code) throw new FeishuStop('FEISHU_STATE_INVALID');
  await useAuthStore().renewIfStale();
  return feishuLogin.LoginFeishu({
    code: landing.code,
    codeVerifier: attempt.verifier,
    state: attempt.state,
  });
}

/** 处理两个固定地址带来的内容。 */
async function land(landing: CallbackLanding | EntryLanding) {
  const entry = landing.kind === 'entry' ? landing : undefined;
  const current = begin({ auto: entry?.auto, target: entry?.target });
  try {
    const reply =
      landing.kind === 'entry'
        ? await openEntry(landing)
        : await finishBrowser(landing);
    await settle(reply, current);
  } catch (error) {
    // 本人已经改用口令时，不再打断。
    if (current === turn) await fail(error);
    else console.warn('[飞书登录] 已改用其他方式，忽略迟到的结果');
  }
}

/** 授权页必须是 https 地址，并且要有校验值，否则不跳转。 */
function authorizePage({ authorizeUrl: url, state }: BeginReply) {
  if (!state || !url || !/^https:\/\/[^\s\\]+$/.test(url))
    throw new FeishuStop('UNKNOWN');
  return { state, url };
}

/** 在浏览器里开始。只把摘要发给服务器，原文留在本标签页。 */
async function startBrowser(target?: string) {
  const current = begin({ target });
  try {
    const proof = await createProof();
    const reply = await feishuLogin.BeginFeishu({
      codeChallenge: proof.challenge,
      mode: 'BROWSER',
    });
    const { state, url } = authorizePage(reply);
    if (current !== turn) return;
    // 跳转前才保存，没有跳转就不留下原文。
    keepAttempt({ state, target, verifier: proof.verifier });
    // 从短码网址来的，短码也要跟着回来。
    stashVisit();
    window.location.assign(url);
  } catch (error) {
    if (current !== turn) return;
    cancel();
    explain(error);
  }
}

// 出现这些情况时凭据已经作废，留在绑定页也不能再试。
const ended = new Set([
  'ATTEMPTS_USED',
  'FEISHU_DISABLED',
  'FEISHU_TICKET_INVALID',
  'SIGN_IN_FAILED',
]);

/** 绑定没有成功。还能再试就留在绑定页，否则重新开始。 */
async function refuse(error: unknown, current: number) {
  // 本人已经离开绑定页时，不再打断。
  if (current !== turn) {
    console.warn('[飞书登录] 已离开绑定页，忽略迟到的结果');
    return;
  }
  if (ended.has(feishuNotice(error).reason)) return fail(error);
  busy.value = false;
  explain(error);
}

/** 用 HR 账号和口令完成绑定。口令加密后才提交。 */
async function bind(form: { password: string; username: string }) {
  const ticket = page.value?.ticket;
  if (busy.value || !ticket) return;
  const current = turn;
  busy.value = true;
  notice.value = undefined;
  journey = { ...journey, bound: true };
  try {
    // 账号可以照原样提交，口令不能。
    const reply = await feishuLogin.BindFeishu({
      password: encryptPassword(form.password),
      ticket,
      username: form.username,
    });
    await settle(reply, current);
  } catch (error) {
    await refuse(error, current);
  }
}

/** 改用口令。设备上还有登录时先退出，登录页才会显示。 */
async function leave() {
  cancel();
  notice.value = undefined;
  if (useAccessStore().accessToken) await useAuthStore().logout(false);
  await openLogin();
}

/** 供页面使用的状态和操作。 */
export function useFeishuFlow() {
  return {
    bind,
    busy,
    cancel,
    land,
    leave,
    notice,
    page,
    phase,
    startBrowser,
  };
}
