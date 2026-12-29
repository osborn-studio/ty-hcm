// 人员服务入口，沿用当前管理端会话和选账标志。
import { useAccessStore } from '@vben/stores';

import { onPersonnelClear } from '../stores/personnel';
import { createPersonnelGroups } from './composables/personnel-groups';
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

// 保留旧版只读花名册的三个方法。
export const personnelApi = createPersonnelApi(
  hcmApiClient.enterprisePersonnel,
  ready,
);

// 仅复用生成服务实例，不缓存业务数据。
let groups: ReturnType<typeof createPersonnelGroups> | undefined;

// 组件外调用。
export function fetchPersonnel() {
  return (groups ??= createPersonnelGroups(hcmApiClient));
}

// 组件内注册同步失权清理，例如关闭抽屉、清空草稿。
export function usePersonnel(clear?: () => void) {
  if (clear) onPersonnelClear(clear);
  return fetchPersonnel();
}
