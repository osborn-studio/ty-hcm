// 交接接口只接收生成契约规定的字段。所有管理人身份、账套和核准资料均在服务端复验。
import type { HcmAdminConfirm, HcmAdminInput } from '#/api';

import { hcmApiClient } from '#/api/client';

// 明确列出允许预览的字段，忽略来自组件的其他属性。
function intent(input: HcmAdminInput) {
  return {
    action: input.action,
    userId: input.userId,
    guardVersion: input.guardVersion,
    reason: input.reason,
    from: input.from,
    until: input.until,
    requestKey: input.requestKey,
  };
}

/** 无缓存的管理状态及办理操作，重试仅复用既有票据。 */
export function useHcmAdministration() {
  const api = hcmApiClient.hcmPlatform;
  return {
    read: (userId = 0) => api.GetAdminStatus({ userId }),
    preview: (input: HcmAdminInput) => api.PreviewAdmin(intent(input)),
    change: (input: HcmAdminConfirm) =>
      api.ChangeAdmin({
        action: input.action,
        userId: input.userId,
        requestKey: input.requestKey,
        ticket: input.ticket,
      }),
  };
}
