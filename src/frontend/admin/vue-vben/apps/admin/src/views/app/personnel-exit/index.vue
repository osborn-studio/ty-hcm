<script setup lang="ts">
// 图45至48入口。列表常驻，办理和查看各自只持有当前原单。
import type { Editing } from './detail';
import type { Row } from './list';

import { onMounted, ref, shallowRef, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { notification } from 'ant-design-vue';

import { personnelMessage, usePersonnel } from '#/api';
import { routeOwner } from '#/views/app/workflow/tickets/route-owner';

import ActionDialog from './action-dialog.vue';
import { resume } from './detail';
import Editor from './editor.vue';
import ExitDetail from './exit-detail.vue';
import ExitList from './exit-list.vue';
import { revisionTarget } from './issue';
import { actionsFor } from './list';

const route = useRoute(); // 名册入口的随机键
const router = useRouter();
const ours = routeOwner(route); // 当前地址是否归这一份页面
const api = usePersonnel(clear);
const list = ref<InstanceType<typeof ExitList>>();
const editing = shallowRef<{ initial?: string } & Partial<Editing>>();
const selected = shallowRef<{ action: string; row: Row }>();
const detail = shallowRef<Row>();
const epoch = ref(0); // 失效时取消原单读取

// 关闭后全部重新取授权。
function clear() {
  epoch.value++;
  editing.value = undefined;
  selected.value = undefined;
  detail.value = undefined;
}

// 只清掉本业务的临时入口。
function close() {
  clear();
  const { caseId, kind } = route.query;
  if (route.name === 'PersonnelExit' && (caseId || kind === 'exit'))
    void router.replace({ name: 'PersonnelExit' });
}

// 返回办理前的筛选和页签。
async function reload() {
  return (await list.value?.reload()) ?? [];
}

// 办结后同步刷新抽屉中的交接进度，不保留已经移出当前页或失权的单据。
async function refreshDetail() {
  const current = detail.value;
  if (!current?.caseId) return;
  const items = await reload();
  if (detail.value !== current) return;
  detail.value = items.find(
    (row) =>
      row.caseId === current.caseId &&
      row.revisionId === current.revisionId &&
      actionsFor(row).includes('FOLLOWUP'),
  );
}

// 只有明确成功或已处理的动作返回列表。
function done() {
  close();
  void reload();
}

// 从名册进入只传不透明键，查询交由选人组件取一次。顶栏「新建」不带键，由经办人自己选人。
watch(
  () => [route.name, route.query.kind, route.query.key],
  ([name, kind, key]) => {
    if (name !== 'PersonnelExit' || kind !== 'exit' || !ours()) return;
    clear();
    editing.value = typeof key === 'string' ? { initial: key } : {};
  },
  { immediate: true },
);

// 今日页只带单号和动作。必须命中刚读到的清单，没有就停在清单。
async function locate(id: unknown, action: unknown) {
  if (route.name !== 'PersonnelExit' || typeof id !== 'string' || !ours())
    return;
  const items = await reload();
  const row = items.find((item) => item.caseId === id);
  if (!row || route.query.caseId !== id) return;
  const actions = actionsFor(row);
  const wanted = String(action ?? 'VIEW');
  open(actions.includes(wanted) ? wanted : 'VIEW', row);
}
onMounted(() => locate(route.query.caseId, route.query.action));
watch(
  () => route.query.caseId,
  (id) => locate(id, route.query.action),
);

// 先展示原稿，不能依据列表摘要重建离职说明。
async function edit(row: Row) {
  const id = epoch.value;
  try {
    const reply = await api.approval.ReadPersonnelPageCompare(
      revisionTarget(row),
    );
    if (id === epoch.value) editing.value = { row, ...resume(reply) };
  } catch (error) {
    if (id === epoch.value)
      notification.error({ message: personnelMessage(error) });
  }
}

// 经办人主动接受新的稿件版本才替换原输入。
function reopen(value: Editing) {
  clear();
  editing.value = value;
}

// 每次打开前都重新检查行操作，已撤回的菜单不能继续使用。
function open(action: string, row?: Row) {
  clear();
  if (action === 'start') {
    editing.value = {};
    return;
  }
  if (!row || !actionsFor(row).includes(action)) return;
  if (
    action === 'EDIT' ||
    (action === 'SUBMIT' && row.actions?.includes('EDIT'))
  )
    return edit(row);
  if (['FOLLOWUP', 'QUERY', 'VIEW'].includes(action)) {
    detail.value = row;
    return;
  }
  selected.value = { action, row };
}
</script>
<template>
  <div class="h-full">
    <!-- 路由过渡必须有稳定的元素根。这条注释也要放在根节点里面，放外面会让下一页空白。 -->
    <ExitList v-show="!editing" ref="list" @open="open" @clear="clear" />
    <Editor
      v-if="editing"
      :key="epoch"
      v-bind="editing"
      :reload="reload"
      @close="close"
      @refresh="reload"
      @reopen="reopen"
    />
    <ExitDetail
      v-if="detail"
      :key="epoch"
      :row="detail"
      @close="close"
      @refresh="refreshDetail"
    />
    <ActionDialog
      v-if="selected"
      :key="epoch"
      v-bind="selected"
      @done="done"
      @close="close"
      @refresh="reload"
    />
  </div>
</template>
