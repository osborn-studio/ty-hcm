/**
 * ApiClient 单例
 *
 * 生成的代码提供了统一的 ApiClient，它通过 ClientTransport 接口发送请求。
 * 这里将已有的 requestApi（基于 axios 的 RequestClient）适配为 ClientTransport，
 * 保留 token 注入、错误拦截、自动刷新等全部已有逻辑。
 */
import {
  type ClientTransport,
  createApiClient,
} from '#/api/generated/admin/service/v1';
import { createApiClient as createHcmClient } from '#/api/generated/hcm/admin/service/v1';
import { requestApi } from '#/transport/rest';

const transport: ClientTransport = {
  unary(path, method, body, _meta) {
    return requestApi({ body, method, path });
  },
  serverStream(path, _meta) {
    // 此客户端仅支持平台的普通 HTTP 请求。
    throw new Error(`serverStream not supported via ApiClient: ${path}`);
  },
  duplexStream(path, _meta) {
    throw new Error(`duplexStream not supported via ApiClient: ${path}`);
  },
};

export const apiClient = createApiClient(transport);

// 业务和平台共享同一请求通道，不创建第二套凭证和拦截器。
export const hcmApiClient = createHcmClient({
  ...transport,
  byteStream(path) {
    throw new Error(`byteStream not supported via ApiClient: ${path}`);
  },
});
