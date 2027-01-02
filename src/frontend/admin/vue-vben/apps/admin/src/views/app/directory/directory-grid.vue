<script lang="ts" setup>
// 组织、岗位、用户与角色的清单。电脑用表格，手机两三行一条，动作和权限一致。
import type { DirectoryOptions, Resource, Row } from './model';
import type { RowAction } from './row-actions';

import { computed, nextTick, onMounted, ref, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { useMediaQuery } from '@vueuse/core';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { OsList, OsRow, OsStatus } from '#/components/os';

import { cellText, nestedRows, rowState } from './directory-cells';
import {
  columnTitle,
  directoryColumns,
  fieldNames,
  underName,
} from './directory-columns';
import { messages } from './locales';
import { rowActions } from './row-actions';
import RowMenu from './row-menu.vue';
import { useWords } from './words';

const props = defineProps<{
  bookRole: boolean; // 选账后原目录只改权限树
  business: boolean; // 是否提供工作台业务操作
  businessTree?: boolean; // 原组织树加载了业务日版本
  definitions: boolean; // 企业角色来源和业务状态
  has: (kind: string) => boolean; // 查看权限
  inspectUser?: boolean; // 当前用户可在目录核查单人权限
  members: boolean; // 允许查看双向关系
  options: DirectoryOptions; // 有权查看的关联
  resource: Resource; // 当前页面
  rows: Row[]; // 服务端授权并筛选的记录
  writable: boolean; // 操作权限
}>();
const emit = defineEmits<{
  definition: [row: Row];
  edit: [row: Row];
  inspect: [row: Row];
  members: [row: Row];
  review: [row: Row];
  saved: [];
}>();
const { t, locale } = useI18n({ messages, useScope: 'local' });
const w = useWords();
const phone = useMediaQuery('(max-width: 760px)');
const tree = props.resource === 'org';
const fields = fieldNames(props);
const first = fields[0] ?? 'name'; // 名称列
const under = underName(props); // 名称下面的编码或登录名

// 名称回显仅使用授权集合。每次刷新按最新候选重算。
function cell(row: Row, key: string) {
  const { businessTree, options } = props;
  return cellText(row, key, {
    businessTree,
    locale: locale?.value,
    options,
    t,
    w,
  });
}

// 手机上编码和类型排在第二行，关联内容排在第三行并写明是什么。
const short = new Set(['code', 'type', 'username']);
const brief = fields.filter((key) => short.has(key));
const long = fields.slice(1).filter((key) => !short.has(key));
// 有内容的逐项写，没有内容的合成一句，不重复好几遍。
function facts(row: Row) {
  const named = long.map((key) => ({
    title: t(columnTitle(key, props)),
    text: String(cell(row, key)),
  }));
  const empty = named.filter(({ text }) => text === w('none'));
  const names = empty.map(({ title }) => title).join(w('comma'));
  return [
    ...named
      .filter((item) => !empty.includes(item))
      .map(({ text, title }) => `${title} ${text}`),
    ...(names ? [w('noneOf', { names })] : []),
  ];
}
const listed = computed(() =>
  tree ? nestedRows(props.rows) : props.rows.map((row) => ({ depth: 0, row })),
);

// 状态文字没有给出时不猜。
function state(row: Row) {
  const { good, text } = rowState(row, props.definitions);
  const kind: 'good' | 'note' = good ? 'good' : 'note';
  return { kind, text: text ? t(text) : w('unread') };
}

// 同一时间只展开一行的「更多」。
const opened = ref<number>();
function toggle(row: Row) {
  opened.value = opened.value === row.id ? undefined : row.id;
}
watch(
  () => props.rows,
  () => (opened.value = undefined),
);

// 动作文字沿用原来的说法，业务办理的文字由它自己写。
function label(action: RowAction) {
  if (action === 'business') return '';
  const texts = {
    'access-detail': 'accessDetail',
    edit: props.bookRole ? 'tree' : 'edit',
    members: 'members',
    'org-review': 'orgReview',
    'role-detail': 'detail',
  };
  return t(texts[action]);
}

// 表格和手机清单用同一套动作。
function menu(row: Row) {
  const plan = rowActions(row, props);
  return {
    label,
    name: String(cell(row, first)),
    note: plan.note && t(plan.note),
    open: opened.value === row.id,
    plan,
    resource: props.resource,
    row,
  };
}

// 搜索时树形展示会临时提升匹配节点。编辑只能使用真实上级和服务端版本。
function original(row: Row) {
  return props.rows.find((item) => item.id === row.id);
}
function run(action: RowAction, row: Row) {
  const source = original(row);
  if (action === 'access-detail') return emit('inspect', source ?? row);
  if (action === 'members') return emit('members', source ?? row);
  if (action === 'role-detail') return emit('definition', source ?? row);
  if (!source) return;
  if (action === 'org-review') return emit('review', source);
  emit('edit', source);
}

const [Grid, api] = useVbenVxeGrid({
  gridOptions: {
    columns: directoryColumns(props, t),
    // 行高随内容走，长名称和展开的动作都能看全。
    showOverflow: false,
    rowConfig: { isHover: true, keyField: 'id', useKey: true },
    pagerConfig: { enabled: false },
    toolbarConfig: { enabled: false },
    proxyConfig: { enabled: false },
    // 表格有多高就排多高，只滚动整个页面。
    minHeight: 0,
    round: false,
    scrollY: { enabled: false },
    treeConfig: tree
      ? {
          transform: true,
          rowField: 'id',
          parentField: 'parentId',
          childrenField: 'children',
          expandAll: true,
        }
      : undefined,
  },
});
// 不向 VxeGrid 传递草稿或原始响应，防止树展开状态污染编辑数据。
async function display(list: Row[]) {
  // 手机上没有画表格，不用放数据。
  if (phone.value) return;
  const ids = new Set(list.map((i) => i.id));
  const data = list.map((i) => ({
    ...i,
    parentId: ids.has(i.parentId) ? i.parentId : 0,
  }));
  await api.grid?.reloadData(data);
  if (tree) await api.grid?.setAllTreeExpand(true);
}
// 切换组织来源会重新配置树列，挂载时已有首批数据。
onMounted(() => {
  if (tree && props.rows.length > 0) void display(props.rows);
});
watch(() => props.rows, display, { flush: 'post' });
// 从手机宽度转回电脑宽度，表格是新画的，要重新放一次数据。
watch(phone, async (small) => {
  if (small) return;
  await nextTick();
  await display(props.rows);
});
</script>
<template>
  <OsList v-if="phone" class="directory-list" :label="t(resource)">
    <OsRow
      v-for="{ depth, row } in listed"
      :key="row.id"
      :style="{ '--directory-depth': depth }"
    >
      <span class="directory-title">
        <span data-testid="directory-name">{{ cell(row, first) }}</span>
        <OsStatus :kind="state(row).kind">{{ state(row).text }}</OsStatus>
      </span>
      <!-- 第二行是编码和类型，第三行是关联内容。 -->
      <template #meta>
        <span v-for="key in brief" :key="key">{{ cell(row, key) }}</span>
        <span class="directory-facts">
          <span v-for="text in facts(row)" :key="text">{{ text }}</span>
        </span>
      </template>
      <template #action>
        <RowMenu
          v-bind="menu(row)"
          @run="run($event, row)"
          @saved="emit('saved')"
          @toggle="toggle(row)"
        />
      </template>
    </OsRow>
  </OsList>
  <Grid v-else class="directory-grid">
    <template #entry="{ row, column }">
      <!-- 名称可以用键盘走到，完整内容同时给读屏和悬停提示。 -->
      <div v-if="column.field === first" :key="row.id">
        <span
          :aria-label="String(cell(row, first))"
          class="directory-cell directory-name"
          data-testid="directory-name"
          tabindex="0"
          :title="String(cell(row, first))"
        >
          {{ cell(row, first) }}
        </span>
        <span v-if="under" class="directory-cell directory-under">
          {{ cell(row, under) }}
        </span>
      </div>
      <!-- 其余各列只显示文字，没有内容也写明。 -->
      <span v-else :key="`${row.id}-${column.field}`" class="directory-cell">
        {{ cell(row, column.field) }}
      </span>
    </template>
    <template #status="{ row }">
      <OsStatus :kind="state(row).kind">{{ state(row).text }}</OsStatus>
    </template>
    <template #actions="{ row }">
      <RowMenu
        v-bind="menu(row)"
        @run="run($event, row)"
        @saved="emit('saved')"
        @toggle="toggle(row)"
      />
    </template>
  </Grid>
</template>
<style scoped>
/* 手机上没有树形列，下级往里缩一点。 */
.directory-list :deep(.os-row) {
  align-items: flex-start;
  padding-left: calc(var(--directory-depth, 0) * 16px);
}

/* 第一行是名称和状态，第三行是关联内容。 */
.directory-title {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s2);
  align-items: center;
}

.directory-facts {
  display: flex;
  flex-basis: 100%;
  flex-wrap: wrap;
  gap: 2px var(--os-s3);
}

/* 长名称换行，不用省略号藏起来。 */
.directory-cell {
  display: block;
  overflow-wrap: anywhere;
  white-space: normal;
}

.directory-name {
  font-weight: var(--os-w-medium);
}

.directory-under {
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 表格只留横线，外框由外面的卡片画。 */
.directory-grid {
  height: auto;
  background: transparent;

  :deep(.vxe-grid) {
    padding: 0;
  }

  :deep(.vxe-table--border-line) {
    display: none;
  }

  :deep(.vxe-table--render-default) {
    font-size: var(--os-t-md);
    color: var(--os-ink);
  }

  :deep(.vxe-table--header-wrapper) {
    background: var(--os-sunken);
  }

  /* 表头比内容浅一级，只起对照作用。 */
  :deep(.vxe-header--column) {
    font-size: var(--os-t-sm);
    font-weight: var(--os-w-medium);
    color: var(--os-ink-2);
    background: var(--os-sunken);
  }

  :deep(.vxe-cell) {
    padding-right: var(--os-s3);
    padding-left: var(--os-s3);
  }
}
</style>
