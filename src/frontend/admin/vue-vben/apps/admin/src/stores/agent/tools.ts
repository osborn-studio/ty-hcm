// 本人登录过的电脑，以及头像菜单里要不要显示入口。
import type {
  hcmservicev1_AgentTokenList as TokenList,
  hcmservicev1_AgentTokenRemoval as TokenRemoval,
} from '#/api/generated/hcm/admin/service/v1';

import { readonly, ref } from 'vue';

import { agentAccess } from '#/api/composables/agent';

const visible = ref(false); // 确认过才显示，默认没有
export const toolsVisible = readonly(visible);

/** 开启时，或还有有效的登录时才显示入口。关闭后仍要能进去撤销。 */
function keep(list: TokenList) {
  const active = list.items?.some(({ status }) => status === 'ACTIVE');
  visible.value = Boolean(list.enabled || active);
  return list;
}

/** 收起入口。换一个人登录时，不沿用上一个人的结果。 */
export function forgetTools() {
  visible.value = false;
}

/** 读取清单并更新入口。失败时先收起入口，再交给调用方说明。 */
export async function loadTools() {
  forgetTools();
  return keep(await agentAccess.ListAgentTokens({}));
}

/** 本人撤销。服务器返回撤销后的清单，不用再读一次。 */
export async function removeTool(input: TokenRemoval) {
  return keep(await agentAccess.RemoveAgentToken(input));
}
