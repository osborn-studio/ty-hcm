// 每类角色看得到谁的资料，只显示需求规定的适用范围。
import { $t } from '@vben/locales';

// 服务端职责键和语言包键都要认得。
const scopes: Record<string, string> = {
  approvalView: 'approverScope',
  handle: 'operatorScope',
  selfView: 'employeeScope',
  storeView: 'storeScope',
  arrivalView: 'arrivalScope',
  APPROVER: 'approverScope',
  HR: 'operatorScope',
  SELF: 'employeeScope',
  STORE_MANAGER: 'storeScope',
  approver: 'approverScope',
  employee: 'employeeScope',
  operator: 'operatorScope',
  storeManager: 'storeScope',
};

// 未登记的职责按最窄的到岗确认范围说明。
export function dutyScope(duty?: string) {
  const key = scopes[duty ?? ''] ?? 'arrivalScope';
  return $t(`personnelFields.${key}`);
}
