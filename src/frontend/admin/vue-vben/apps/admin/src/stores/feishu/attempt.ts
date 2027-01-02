// 浏览器方式的一次性校验。原文只放当前标签页，取出就删，不进其他存储。
import { returnPage } from './return-page';

const key = `${import.meta.env.VITE_APP_NAMESPACE}-feishu-attempt`;

// 发起登录时留下的内容。
interface Attempt {
  state: string; // 一次性校验值
  target?: string; // 登录后要回到的页面
  verifier: string; // 校验原文
}

/** 按网址可用的写法编码。 */
function encode(bytes: Uint8Array) {
  return btoa(String.fromCodePoint(...bytes))
    .replaceAll('+', '-')
    .replaceAll('/', '_')
    .replaceAll('=', '');
}

/** 生成原文和 S256 摘要。只有摘要会发给服务器。 */
export async function createProof(
  verifier = encode(crypto.getRandomValues(new Uint8Array(32))),
) {
  const digest = await crypto.subtle.digest(
    'SHA-256',
    new TextEncoder().encode(verifier),
  );
  return { challenge: encode(new Uint8Array(digest)), verifier };
}

/** 跳转前留在当前标签页。 */
export function keepAttempt(attempt: Attempt) {
  sessionStorage.setItem(key, JSON.stringify(attempt));
}

/** 清掉没有用完的原文。 */
export function dropAttempt() {
  sessionStorage.removeItem(key);
}

/** 读取并删除。内容损坏时按没有记录处理。 */
function readOnce(): Partial<Attempt> | undefined {
  const raw = sessionStorage.getItem(key);
  dropAttempt();
  try {
    return raw ? JSON.parse(raw) : undefined;
  } catch {
    console.warn('[飞书登录] 本标签页的校验记录已损坏');
    return undefined;
  }
}

/** 校验值与本标签页发出的相同才返回。无论是否相同，原文都已删除。 */
export function takeAttempt(state: string): Attempt | undefined {
  const saved = readOnce();
  if (!state || !saved?.verifier || saved.state !== state) return;
  // 存储可能被改过，要回到的页面再核对一次。
  const target = returnPage(saved.target);
  return { state, verifier: saved.verifier, ...(target ? { target } : {}) };
}
