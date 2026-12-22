// 企业办理沿用统一生成客户端和目录开户的传输加密。
import type { hcmservicev1_UserEdit as UserEdit } from '#/api/generated/hcm/admin/service/v1';

import { hcmApiClient } from '#/api/client';
import { encryptPassword } from '#/stores/password';

export type {
  hcmservicev1_UserEdit as UserEdit,
  hcmservicev1_UserEditImpact as UserEditImpact,
  hcmservicev1_UserEditor as UserEditor,
} from '#/api/generated/hcm/admin/service/v1';

export const enterpriseUsers = hcmApiClient.enterpriseUsers;

// 首次预览前只加密一次，不将明文写入预览状态或二次提交。
export function sealEditor(request: UserEdit): UserEdit {
  const directory = request.directory;
  const data = directory?.data;
  if (!directory || !data?.password) return request;
  const password = encryptPassword(data.password);
  return {
    ...request,
    directory: { ...directory, data: { ...data, password } },
  };
}
