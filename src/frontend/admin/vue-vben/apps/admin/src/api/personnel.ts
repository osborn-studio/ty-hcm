// 只读人员服务入口，沿用当前管理端会话和选账标志。
import { useAccessStore } from '@vben/stores';

import { hcmApiClient } from './client';
import { createPersonnelApi } from './composables/personnel';

// 通用能力读取不授予页面访问权，菜单另由服务端给出。
function ready() {
  const access = useAccessStore();
  return Boolean(
    access.accessToken &&
      access.isAccessChecked &&
      access.accessCodes.includes('hcm:books:enabled') &&
      !access.accessCodes.includes('hcm:books:required'),
  );
}

// 仅提供本批签认的三个读取操作。
export const personnelApi = createPersonnelApi(
  hcmApiClient.enterprisePersonnel,
  ready,
);
