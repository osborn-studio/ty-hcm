// 在飞书里什么时候可以自动登录。只决定要不要试，不作为身份依据。
const space = `${import.meta.env.VITE_APP_NAMESPACE}-feishu`;
const heldKey = `${space}-held`; // 各标签页共用：本人选了不自动登录
const budgetKey = `${space}-auto`; // 每个标签页各记各的
const settled = 5 * 60_000; // 登录成功后正常用过这么久，才允许再自动试

// 上一次自动尝试的结果。
interface Budget {
  at: number; // 时间
  ok: boolean; // 是否已登录成功
}

/** 是否在飞书客户端里。飞书没有公布标识规则，需要真机核实。 */
export function inFeishu() {
  return /lark|feishu/i.test(navigator.userAgent);
}

/** 本人退出或改用口令登录后，不再自动用飞书登录。 */
export function holdAuto() {
  localStorage.setItem(heldKey, '1');
}

/** 本人重新选择飞书登录后恢复。 */
export function releaseAuto() {
  localStorage.removeItem(heldKey);
}

/** 本人是否选了不自动登录。 */
export function autoHeld() {
  return localStorage.getItem(heldKey) === '1';
}

/** 读取本标签页的记录。损坏时按已经试过处理，宁可停下也不循环。 */
function read(): Budget | undefined {
  const raw = sessionStorage.getItem(budgetKey);
  if (!raw) return;
  try {
    return JSON.parse(raw) as Budget;
  } catch {
    console.warn('[飞书登录] 自动登录记录已损坏');
    return { at: 0, ok: false };
  }
}

/** 写入本标签页的记录。 */
function write(budget: Budget) {
  sessionStorage.setItem(budgetKey, JSON.stringify(budget));
}

/** 用掉自动登录的机会，登录成功后由 settleAuto 恢复。 */
export function spendAuto(now = Date.now()) {
  write({ at: now, ok: false });
}

/** 申请自动试一次。上次失败，或刚成功又失效，都不再试。 */
export function claimAuto(now = Date.now()) {
  const last = read();
  if (last && (!last.ok || now - last.at < settled)) return false;
  spendAuto(now);
  return true;
}

/** 登录成功。自动试成功的要正常用一阵才恢复，本人打开的马上恢复。 */
export function settleAuto(auto: boolean, now = Date.now()) {
  if (auto) write({ at: now, ok: true });
  else sessionStorage.removeItem(budgetKey);
}
