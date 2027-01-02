// 今日页只问一个数：有几件组织变更等我处理。没有组织待办这一页的人不问，问不到就当没有。
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { usePersonnel } from '#/api';
import { workflow } from '#/api/composables/enterprise-workflow';
import { bookEpoch } from '#/stores/book-epoch';

import { orgDesk } from '../../workflow/entry';
import { decimal } from '../state';
import { bindAway, bindShown } from './use-today';

const query = { page: 1, pageSize: 1, snapshot: undefined, tab: 'pending' }; // 只要数量，单据只带一行

/** 等我处理的组织变更件数。没有、没读到、没有权限时都是空。 */
export function useOrgCount() {
  const count = ref<string>();
  if (!useRouter().hasRoute(orgDesk)) return count;
  const access = useAccessStore();
  let turn = 0; // 最新一次读取，旧的回复作废
  let active = false; // 页面正在显示
  // 撤下数量，在途的回复也不再接收。
  const clear = () => {
    turn += 1;
    count.value = undefined;
  };
  const load = async () => {
    clear();
    const mine = turn;
    const epoch = bookEpoch.capture();
    const found = await readCount();
    // 期间换了账套、失了权或又读过一次，都不显示。
    if (mine === turn && bookEpoch.current(epoch)) count.value = found;
  };
  // 失权时先撤下，还登录着再按新的权限重读。
  usePersonnel(() => {
    clear();
    if (active && access.accessToken && access.isAccessChecked) void load();
  });
  bindShown((shown) => {
    if (shown && !active) void load();
    if (!shown) clear();
    active = shown;
  });
  bindAway(() => active && void load());
  return count;
}

/** 读一次。服务端按本人权限数，省略就是零，写法不对的不采用。 */
async function readCount() {
  try {
    const { pending } = await workflow.WorkflowDesk(query);
    return decimal(pending) && pending !== '0' ? pending : undefined;
  } catch {
    // 提示是附带的，读不到不打扰今日页。
    return undefined;
  }
}
