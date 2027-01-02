// 从短码网址进来的一次访问。短码只在内存里等本人登录，取走就没有了。
// 本文件不引用其他模块：要在页面程序加载之前，先把短码从地址里拿掉。
export const AGENT_LOGIN_PATH = '/agent-login'; // 短码允许页，和命令行给出的网址相同
export const AGENT_TOOLS_PATH = '/app/ai-tools'; // 「AI 工具」页
// 只核对登录身份的两个页面，不看账套和菜单。
export const agentPages = [AGENT_LOGIN_PATH, AGENT_TOOLS_PATH];

const LIFETIME = 10 * 60 * 1000; // 短码 10 分钟失效，再等也没有用
const LONGEST = 32; // 短码只有 9 个字符，超出的部分没有意义
const key = `${import.meta.env.VITE_APP_NAMESPACE}-agent-visit`;

// 等待登录的一次访问。
interface Visit {
  code: string; // 网址里的短码，没有带时为空
  until: number; // 等到什么时候
}

let visit: undefined | Visit; // 只在内存里

/** 记住要去允许页。路由给的参数可能是数组或空。 */
export function holdVisit(raw: unknown) {
  const first = Array.isArray(raw) ? raw[0] : raw;
  const code = typeof first === 'string' ? first.slice(0, LONGEST) : '';
  visit = { code, until: Date.now() + LIFETIME };
}

/** 登录后要不要先去允许页。过期的不算，后来登录的可能是别人。 */
export function visitWaiting() {
  return Boolean(visit && visit.until > Date.now());
}

/** 取走短码，内存和暂存都不再保留。没有要处理的访问时返回空。 */
export function takeVisit() {
  const code = visitWaiting() ? visit?.code : undefined;
  visit = undefined;
  sessionStorage.removeItem(key);
  return code;
}

/** 用飞书登录要离开本页，先暂存在当前标签页，回来时马上取出并删除。 */
export function stashVisit() {
  if (visit && visitWaiting())
    sessionStorage.setItem(key, JSON.stringify(visit));
}

/** 取出离开前的暂存。内容损坏时按没有处理，日志不带原文。 */
function restore() {
  const raw = sessionStorage.getItem(key);
  sessionStorage.removeItem(key);
  if (!raw) return;
  try {
    const { code, until } = JSON.parse(raw) as Visit;
    visit = { code: String(code).slice(0, LONGEST), until: Number(until) };
  } catch {
    console.warn('[AI 工具] 本标签页暂存的短码已损坏');
  }
}

/** 地址是不是允许页。带 # 和不带 # 的写法都认，返回其中的参数。 */
function readAddress() {
  const { hash, pathname, search } = window.location;
  if (pathname.replace(/\/$/, '') === AGENT_LOGIN_PATH) return search;
  const [path = '', query = ''] = hash.slice(1).split('?');
  if (path.replace(/\/$/, '') === AGENT_LOGIN_PATH) return query;
  return undefined;
}

/** 启动时最先调用。取出短码后马上换掉地址，不新增历史记录。 */
export function captureVisit() {
  restore();
  const query = readAddress();
  // 其他地址不处理，原样交给路由。
  if (query === undefined) return;
  holdVisit(new URLSearchParams(query).get('code'));
  window.history.replaceState(null, '', `/#${AGENT_LOGIN_PATH}`);
}
