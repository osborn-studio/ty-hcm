import { bookEpoch } from '../../stores/book-epoch';
import { clearPersonnel } from '../../stores/personnel';
import { RequestClient } from './request-client';

// 仅作用于当前浏览器上下文，整页重入前取消原账套在途请求。
let requests = new AbortController();
export function releaseBookRequests() {
  const old = requests;
  requests = new AbortController();
  old.abort();
  clearPersonnel();
}

// 即便底层适配器忽略取消，已失效的成功响应也不能回填旧状态。
export async function requestApi({
  path,
  method,
  body,
}: {
  body: null | string;
  method: string;
  path: string;
}) {
  // 每次请求只绑定当前作用域的信号。
  const { signal } = requests;
  let sent = bookEpoch.capture();
  // 仅冲突受限页在锁内主动退出，其他业务请求仍受 pending 限制。
  const exiting =
    sent?.conflict && method === 'POST' && path === 'admin/v1/logout';
  if (
    !bookEpoch.current() ||
    (sent?.pending && !exiting && !/\/books(?:\/select)?$/.test(path))
  )
    throw new DOMException('Book selection changed', 'AbortError');
  const result = await RequestClient.getInstance().request(path, {
    method,
    // 仅统一认证层对本次有效 401 的那一次重试允许接纳新凭据。
    acceptRenewal: () => {
      if (sent?.choice === bookEpoch.capture()?.choice && !signal.aborted)
        sent = bookEpoch.capture();
    },
    // 菜单单独协商版本，重试沿用同一个请求头。
    headers:
      path === 'admin/v1/routes' && method === 'GET'
        ? { 'X-Hcm-Personnel-Entry': '3' }
        : {},
    data: body,
    signal,
  } as never);
  if (signal.aborted || !bookEpoch.current(sent))
    throw new DOMException('Book selection changed', 'AbortError');
  return result;
}
