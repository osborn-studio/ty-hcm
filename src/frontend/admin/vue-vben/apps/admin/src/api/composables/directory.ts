import type {
  DirectoryChange,
  DirectoryQuery,
} from '#/api/generated/hcm/identity/service/v1';
import type { DirectoryOptions, Resource } from '#/views/app/directory/model';

import { hcmApiClient } from '#/api/client';
import { encryptPassword } from '#/stores/password';

const service = hcmApiClient.platformDirectory;
const readers = {
  org: service.ListOrgUnits,
  position: service.ListPositions,
  user: service.ListUsers,
  role: service.ListRoles,
  permission: service.ListPermissions,
};
const creators = {
  org: service.CreateOrgUnit,
  position: service.CreatePosition,
  user: service.CreateUser,
  role: service.CreateRole,
};
const updates = {
  org: service.UpdateOrgUnit,
  position: service.UpdatePosition,
  user: service.UpdateUser,
  role: service.UpdateRole,
};

// 统一走已有客户端、认证和错误拦截器。
export function listDirectory(
  kind: keyof DirectoryOptions,
  query: Partial<DirectoryQuery>,
) {
  return readers[kind](query as DirectoryQuery);
}

// 只加密开户初始密码。不覆盖原始草稿，失败后可在原表单修正。
export function saveDirectory(kind: Resource, input: DirectoryChange) {
  if (input.id) return updates[kind](input);
  if (kind === 'user' && input.data?.password) {
    const data = {
      ...input.data,
      password: encryptPassword(input.data.password),
    };
    return creators.user({ ...input, data });
  }
  return creators[kind](input);
}
