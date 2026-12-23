<script lang="ts" setup>
// 复用 Holo 组织、岗位、用户与角色的 VxeGrid 列和组织树配置。
import type { DirectoryOptions, Resource, Row } from './model';

import type { VxeGridProps } from '#/adapter/vxe-table';

import { onMounted, watch } from 'vue';

import { useI18n } from '@vben/locales';

import { Button, Tag } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';

import { historyCell } from '../opm/org_unit/history';
import { canEditTree } from '../permission/role/definitions';
import BusinessActions from './business-actions.vue';
import { messages } from './locales';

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
const tree = props.resource === 'org';
const names: Record<Resource, string[]> = {
  org: props.businessTree
    ? [
        'name',
        'code',
        'orgCategory',
        'orgBrand',
        'orgOwner',
        'orgPeriod',
        'orgPath',
      ]
    : ['name', 'code', 'type', 'leaderName', 'sortOrder'],
  position: ['name', 'code', 'type', 'orgUnitName', 'headcount'],
  user: ['realname', 'username', 'orgUnitIds', 'positionIds', 'roleIds'],
  role: props.definitions
    ? ['name', 'origin', 'permissionIds', 'memberIds']
    : ['name', 'code', 'permissionIds', 'memberIds', 'sortOrder'],
};
const checks: Record<string, Resource> = {
  leaderName: 'user',
  memberIds: 'user',
  orgUnitName: 'org',
  orgUnitIds: 'org',
  positionIds: 'position',
  roleIds: 'role',
};
const labels: Record<string, keyof DirectoryOptions> = {
  orgUnitIds: 'org',
  positionIds: 'position',
  roleIds: 'role',
};

// 短字段固定最小宽度，名称列优先占用空间。
function width(field: string) {
  if (field === 'actions' && props.inspectUser) return 190;
  if (field === 'orgPath') return 260;
  if (field === 'orgPeriod') return 255;
  if (field === 'actions' && props.businessTree) return 144;
  if (field === 'actions' && props.definitions) return 230;
  if (field === 'permissionIds' && props.bookRole) return 170;
  // 工作台模式为业务办理保留空间，成员入口只出现在授权可见的角色行。
  if (field === 'actions' && props.business)
    return props.resource === 'role' ? 260 : 200;
  if (field === 'actions' && props.members) return 155;
  if (field === 'actions') return 116;
  return [
    'headcount',
    'memberIds',
    'permissionIds',
    'sortOrder',
    'status',
  ].includes(field)
    ? 94
    : 130;
}

// 权限过滤先于生成列，关联未授权时没有占位编号和统计。
function columns(): VxeGridProps<Row>['columns'] {
  const keys = names[props.resource].filter(
    (k) => !checks[k] || props.has(checks[k]),
  );
  return [...keys, 'status', 'actions'].map((field, index) => ({
    // permissionIds 仅统计 Holo 通用树，业务模板在角色详情中单独展示。
    title: t(
      props.bookRole && field === 'permissionIds'
        ? 'generalPermissions'
        : field,
    ),
    field,
    treeNode: tree && index === 0,
    // 常用操作固定在右侧，名称列保留独立换行空间。
    // 名称按实际行高换行，避免全局省略配置裁切多行。
    showOverflow:
      index === 0 && ['position', 'user'].includes(props.resource)
        ? false
        : undefined,
    fixed: field === 'actions' ? 'right' : undefined,
    width: field === 'actions' ? width(field) : undefined,
    minWidth: index === 0 ? 200 : width(field),
    align: index === 0 ? 'left' : 'center',
    slots: { default: ['actions', 'status'].includes(field) ? field : 'entry' },
  }));
}

// 名称回显仅使用授权集合。每次刷新按最新候选重算。
function cell(row: Row, key: keyof Row) {
  if (props.businessTree && key.startsWith('org'))
    return historyCell(row, key, t, locale?.value);
  if (String(key) === 'origin')
    return row.definition?.kind ? t(row.definition.kind) : '—';
  const value = row[key];
  if (key === 'type') return t(`kind.${value}`);
  if (Array.isArray(value)) {
    const kind = labels[key];
    if (!kind) return value.length;
    return (
      props.options[kind]
        .filter((i) => i.id && value.includes(i.id))
        .map((i) => i.name)
        .join('、') || '—'
    );
  }
  if (['headcount', 'memberIds', 'permissionIds', 'sortOrder'].includes(key))
    return value ?? 0;
  return value || '—';
}

// 搜索时树形展示会临时提升匹配节点。编辑只能使用真实上级和服务端版本。
function edit(id: number) {
  const original = props.rows.find((item) => item.id === id);
  if (original && props.businessTree) return emit('review', original);
  if (original) emit('edit', original);
}

const [Grid, api] = useVbenVxeGrid({
  gridOptions: {
    columns: columns(),
    // 仅平面岗位和用户列表需要长名称自适应行高。
    showOverflow: !['position', 'user'].includes(props.resource),
    rowConfig: { isHover: true, keyField: 'id', useKey: true },
    pagerConfig: { enabled: false },
    toolbarConfig: { enabled: false },
    proxyConfig: { enabled: false },
    height: 'auto',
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
</script>
<template>
  <Grid>
    <template #entry="{ row, column }">
      <span
        :key="row.id"
        class="focus-visible:outline-primary block whitespace-normal break-words focus-visible:rounded-sm focus-visible:outline-2"
        :data-testid="
          column.field === names[resource][0] ? 'directory-name' : undefined
        "
        :tabindex="column.field === names[resource][0] ? 0 : undefined"
        :title="
          column.field === names[resource][0]
            ? String(cell(row, column.field))
            : undefined
        "
        :aria-label="
          column.field === names[resource][0]
            ? String(cell(row, column.field))
            : undefined
        "
      >
        {{ cell(row, column.field) }}
      </span>
    </template>
    <template #status="{ row }">
      <Tag
        v-if="definitions"
        :color="
          row.definition?.state === 'ENABLED'
            ? 'green'
            : row.definition?.state === 'DRAFT'
              ? 'blue'
              : 'default'
        "
      >
        {{ row.definition?.state ? t(row.definition.state) : '—' }}
      </Tag>
      <Tag v-else-if="['ON', 'NORMAL'].includes(row.status)" color="green">
        {{ t('on') }}
      </Tag>
      <Tag v-else>{{ t('off') }}</Tag>
    </template>
    <template #actions="{ row }">
      <Button
        v-if="inspectUser && resource === 'user' && row.id"
        type="link"
        size="small"
        data-testid="access-detail"
        @click="emit('inspect', row)"
      >
        {{ t('accessDetail') }}
      </Button>
      <Button
        v-if="definitions"
        type="link"
        size="small"
        data-testid="role-detail"
        @click="emit('definition', row)"
      >
        {{ t('detail') }}
      </Button>
      <Button
        v-if="businessTree && writable && row.status !== 'OFF'"
        data-testid="org-review"
        type="link"
        size="small"
        @click="edit(row.id)"
      >
        {{ t('orgReview') }}
      </Button>
      <span
        v-else-if="row.protected && resource === 'role' && !definitions"
        class="text-muted-foreground"
      >
        {{ t('locked') }}
      </span>
      <Button
        v-else-if="!businessTree && writable && (!bookRole || canEditTree(row))"
        data-testid="edit"
        type="link"
        size="small"
        @click="edit(row.id)"
      >
        {{ t(bookRole ? 'tree' : 'edit') }}
      </Button>
      <span v-else-if="!definitions" class="text-muted-foreground">{{
        t('readonly')
      }}</span>
      <!-- 查看与编辑分别核权，双向写入仍使用用户更新服务。 -->
      <Button
        v-if="members && (!definitions || row.version)"
        data-testid="members"
        size="small"
        type="link"
        @click="emit('members', row)"
      >
        {{ t('members') }}
      </Button>
      <BusinessActions
        v-if="business"
        :resource="resource"
        :row="row"
        @saved="emit('saved')"
      />
    </template>
  </Grid>
</template>
