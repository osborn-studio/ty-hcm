// AI 工具登录的接口。错误原样抛出，由页面按原因码说明。
import { hcmApiClient } from '#/api/client';

export const agentAccess = hcmApiClient.agentAccess; // 本人核对短码、查看和撤销
export const agentAdmin = hcmApiClient.enterpriseAgentAccess; // 管理员查看和撤销
