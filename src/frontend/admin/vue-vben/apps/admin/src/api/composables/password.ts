// 改密码、当面重置的接口。错误原样抛出，由页面按原因码说明。
import { hcmApiClient } from '#/api/client';

export const selfPassword = hcmApiClient.selfPassword; // 本人改密码、用凭据设新密码
export const passwordResets = hcmApiClient.enterprisePassword; // 管理员当面发凭据
