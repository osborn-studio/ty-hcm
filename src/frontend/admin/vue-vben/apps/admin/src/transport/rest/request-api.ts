import { RequestClient } from './request-client';

// 仅作用于当前浏览器上下文，整页重入前取消原账套在途请求。
let requests = new AbortController();
export function releaseBookRequests() {
  const old = requests;
  requests = new AbortController();
  old.abort();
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
  const result = await RequestClient.getInstance().request(path, {
    method,
    data: body,
    signal,
  } as never);
  if (signal.aborted)
    throw new DOMException('Book selection changed', 'AbortError');
  return result;
}
