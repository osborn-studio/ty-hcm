---
name: go-wind-admin-frontend
description: Use when developing the Vue3/Vben frontend under src/frontend/admin/vue-vben — adding views/api composables, editing transport/router/stores/preferences, running pnpm dev:antd, or debugging frontend issues. Loads the frontend view/api SOP and red-lines.
---

# Go-Wind Admin 前端开发 Skill

> 本 skill 是前端**操作手册**（API Composable SOP / 视图开发 SOP / 新建模块 Checklist / 红线）。
> **系统架构与跨域契约**（monorepo 拓扑 / 自研 transport / 权限模型 / 端口 / 后端对接）见蓝图：[`../../constraints/tech_stack/frontend.md`](../../constraints/tech_stack/frontend.md)

## 何时使用（When to use）

- 新增视图页面 / API composable / 路由模块 / store / preferences
- 调试 `pnpm dev:antd` / 5666 / 7788 后端对接 / 7789 SSE 连接
- 编辑 transport（rest/sse）/ bootstrap.ts / authentication.store.ts
- VbenForm / VxeGrid / Drawer 表单相关开发
- 权限模型（v-access / accessCodes / generateAccess）开发

## 关键红线（违反即返工）

1. **强制 pnpm**：`pnpm@10.19.0` + `only-allow pnpm`，npm/yarn 被拒。
2. **包名 ≠ 目录名**：`@vben/web-antd` 对应物理目录 `apps/admin/`，启动 `pnpm dev:antd`。
3. **dev 端口 5666**：`VITE_PORT=5666`，访问 `http://localhost:5666`。
4. **后端 baseURL 7788 / SSE 7789 / Nitro mock 关闭**：`VITE_GLOB_API_URL=http://localhost:7788`、`VITE_GLOB_SSE_URL=http://localhost:7789/events`、`VITE_NITRO_MOCK=false`。详细对接契约见蓝图 §4。
5. **`src/api/generated/` 禁止手改**：protobuf 自动生成（protoc-gen-typescript-http），重新生成会覆盖。
6. **逻辑层（composables/stores/utils）新逻辑必须测试先行（经典 TDD 红-绿-重构，vitest）**；`.vue` 视图层不强制单测，走 typecheck + 浏览器取证验收；范围与门禁见 `.harness/constraints/TECH_STACK.md`（TDD 工作流）。

---
## API Composable SOP（业务层调用规范）

> 跨域对接契约（baseURL / token / 401 / 刷新 / SSE / AES）详见 [§4](#4-后端对接契约重点章节)。本章不重复定义这些值。

### 11.1 API 两层架构总览

```
generated/  +  client.ts  →  composables/  →  views/stores
(自动生成)     (ApiClient 单例)   (Vue Query hooks)
```

**依赖方向**：`views/stores → composables → apiClient.xxxService → transport.unary → requestApi`

| 层 | 文件路径 | 职责 |
|---|---|---|
| 生成层 | `src/api/generated/` | protobuf 自动生成（`protoc-gen-typescript-http`）。**禁止手改**（红线，见 §11.8） |
| Client 单例 | `src/api/client.ts` | `createApiClient(transport)` 暴露所有 Service Client getter |
| Composables | `src/api/composables/{module}.ts` | Vue Query hooks（`useList*` / `useGet*` / `useCreate*` / `useUpdate*` / `useDelete*`）+ Store 直调（`fetchList*` / `fetch*`）+ 枚举工具 |
| Transport | `src/transport/rest/` | `requestApi` 薄包装 + `RequestClient` axios 单例 + `PaginationQuery`。详见 [§3.5](#35-自研传输层srctransport--与原版-vben-最大区别) 与 [§4](#4-后端对接契约重点章节) |

### 11.2 client.ts — ApiClient 单例（`createApiClient`）

文件路径：`src/api/client.ts`。生成的 `ApiClient` 类通过 `ClientTransport` 接口发送请求；`client.ts` 将已有的 `requestApi`（基于 axios 的 `RequestClient`）适配为 `ClientTransport`，**保留 token 注入、错误拦截、自动刷新等全部已有逻辑**（详见 [§4.2](#42-token-注入) / [§4.3](#43-401--认证失败处理) / [§4.4](#44-token-刷新机制)）。

```typescript
import {
  type ClientTransport,
  createApiClient,
} from '#/api/generated/admin/service/v1';
import { requestApi } from '#/transport/rest';

const transport: ClientTransport = {
  unary(path, method, body, _meta) {
    return requestApi({ body, method, path });
  },
  serverStream(path, _meta) {
    throw new Error(`serverStream not supported via ApiClient: ${path}`);
  },
  duplexStream(path, _meta) {
    throw new Error(`duplexStream not supported via ApiClient: ${path}`);
  },
};

export const apiClient = createApiClient(transport);
```

> **关键约束**：`serverStream` / `duplexStream` 在 `transport.unary` 适配器中**直接抛错**——SSE 不走 ApiClient，由独立的 `transport/sse` 模块承担（详见 [§4.6](#46-sse实时站内信)）。

**ApiClient 暴露的 Service Client getter**（按域分组）：

| 域 | Service Client |
|---|---|
| 管理门户 | `apiClient.adminPortalService` |
| API 管理 | `apiClient.apiService` |
| 认证 | `apiClient.authenticationService` |
| 字典 | `apiClient.dictEntryService` / `apiClient.dictTypeService` |
| 文件 | `apiClient.fileService` / `apiClient.fileTransferService` |
| 内部消息 | `apiClient.internalMessageService` / `...CategoryService` / `...RecipientService` |
| 语言/登录策略 | `apiClient.languageService` / `apiClient.loginPolicyService` |
| 组织/岗位 | `apiClient.orgUnitService` / `apiClient.positionService` |
| 权限 | `apiClient.permissionService` / `apiClient.permissionGroupService` |
| 菜单/角色/用户/租户/任务/资料 | `apiClient.menuService` / `roleService` / `userService` / `tenantService` / `taskService` / `userProfileService` |
| 审计日志 | `apiClient.apiAuditLogService` / `dataAccessAuditLogService` / `loginAuditLogService` / `operationAuditLogService` / `permissionAuditLogService` |
| 策略评估 | `apiClient.policyEvaluationLogService` |

### 11.3 `requestApi` 薄包装用途

`src/transport/rest/request-api.ts` 的 `requestApi({ path, method, body })` 是給 protobuf 生成层的 `ClientTransport.unary` 用的薄包装——业务层**不直接调用** `requestApi`，而是通过 composables → `apiClient.xxxService.Method()`。详见 [§3.5.1](#351-rest-层srctransportrest)。

### 11.4 Composables 命名约定与标准签名

文件路径：`src/api/composables/{module-name}.ts`。每个 composable 文件直接导入 `apiClient` 并调用对应 Service Client。

**命名约定**：

| 用途 | 组件内 hook | Store / 外部调用 |
|---|---|---|
| 列表查询 | `useList{Entity}s(query, options?)` | `fetchList{Entity}s(params)` |
| 详情查询 | `useGet{Entity}(req, options?)` | `fetch{Entity}(params)` |
| 创建 | `useCreate{Entity}(options?)` | — |
| 更新 | `useUpdate{Entity}(options?)`（自动生成 `updateMask`） | — |
| 删除 | `useDelete{Entity}(options?)` | — |
| 枚举工具 | `xxxStatusList`（computed）/ `xxxStatusToColor(status)` / `xxxStatusToName(status)` | — |

**标准签名模板**（业务模块照此实现）：

```typescript
import type {
  xxxservicev1_GetXxxRequest,
  xxxservicev1_ListXxxResponse,
  xxxservicev1_Xxx,
  xxxservicev1_Xxx_Status as Xxx_Status,
} from '#/api/generated/admin/service/v1';

import { computed } from 'vue';
import { i18n } from '@vben/locales';
import {
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

const t = i18n.global.t;

// 列表查询 — 组件内 hook
export function useListXxxs(
  query: PaginationQuery,
  options?: UseQueryOptions<xxxservicev1_ListXxxResponse, Error>,
) {
  return useQuery({
    queryKey: ['listXxxs', query],
    queryFn: () => apiClient.xxxService.List(query.toRawParams()),
    ...options,
  });
}

// 列表查询 — Store / 外部调用
export async function fetchListXxxs(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listXxxs', params],
    queryFn: () => apiClient.xxxService.List(params.toRawParams()),
    retry: 0,
  });
}

// 详情查询 — 组件内 hook
export function useGetXxx(
  req: xxxservicev1_GetXxxRequest,
  options?: UseQueryOptions<xxxservicev1_Xxx, Error>,
) {
  return useQuery({
    queryKey: ['getXxx', req],
    queryFn: () => apiClient.xxxService.Get(req),
    ...options,
  });
}

// 详情查询 — Store / 外部调用
export async function fetchXxx(params: xxxservicev1_GetXxxRequest) {
  return queryClient.fetchQuery({
    queryKey: ['getXxx', params],
    queryFn: () => apiClient.xxxService.Get(params),
    retry: 0,
  });
}

// 创建
export function useCreateXxx(
  options?: UseMutationOptions<object, Error, { data: xxxservicev1_Xxx }>,
) {
  return useMutation({
    mutationFn: ({ data }) => apiClient.xxxService.Create({ data }),
    ...options,
  });
}

// 更新（自动生成 updateMask — 只传变化字段）
export function useUpdateXxx(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values }: { id: number; values: Record<string, any> }) =>
      apiClient.xxxService.Update({
        id,
        data: { ...values } as any,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 删除
export function useDeleteXxx(
  options?: UseMutationOptions<object, Error, number>,
) {
  return useMutation({
    mutationFn: (id) => apiClient.xxxService.Delete({ id }),
    ...options,
  });
}

// 枚举与工具函数
export const xxxStatusList = computed(() => [
  { value: 'ON', label: t('enum.xxx.status.ON') },
  { value: 'OFF', label: t('enum.xxx.status.OFF') },
]);

const XXX_STATUS_COLOR_MAP: Record<string, string> = {
  ON: '#52C41A',
  OFF: '#909399',
  DEFAULT: '#86909C',
};

export function xxxStatusToColor(status: Xxx_Status) {
  return XXX_STATUS_COLOR_MAP[status as string] ?? XXX_STATUS_COLOR_MAP.DEFAULT ?? '#86909C';
}

export function xxxStatusToName(status?: Xxx_Status) {
  const map: Record<string, string> = {
    ON: t('enum.xxx.status.ON'),
    OFF: t('enum.xxx.status.OFF'),
  };
  return map[status as string] ?? '';
}
```

> **注册导出**：在 `src/api/composables/index.ts` 中追加 `export * from './xxx';`，业务层才能从 `#/api` 统一入口导入。

### 11.5 Query Key 命名约定

| 操作 | Query Key 格式 | 示例 |
|---|---|---|
| 列表 | `["list{Entity}s", query]` | `["listUsers", query]` |
| 详情 | `["get{Entity}", req]` | `["getUser", { id: 1 }]` |
| 创建 / 更新 / 删除 | mutation（无 query key） | — |

### 11.6 PaginationQuery 使用模式

`PaginationQuery` 类（`src/transport/rest/pagination.ts`）统一列表查询，**输出后端 `pagination_PagingRequest` 格式**（`page` / `pageSize` / `noPaging` / `fieldMask` / `orderBy` / `query`），默认 `orderBy=['-created_at']`。

```typescript
import { PaginationQuery } from '#/api';

// 基础分页
new PaginationQuery({ paging: { page: 1, pageSize: 20 } });

// 带搜索条件（formValues 自动来自搜索表单）
new PaginationQuery({
  paging: { page: 1, pageSize: 20 },
  formValues: { status: 'ON', name: '关键词' },
});

// 带排序
new PaginationQuery({ orderBy: ['-created_at', 'name'] });

// 不分页（获取全量）— 不传 paging 即全量
new PaginationQuery({ formValues: { status: 'ON' } });

// 只返回指定字段
new PaginationQuery({ fieldMask: 'id,name,status' });
```

### 11.7 特殊模式：Store 直调的纯异步函数 + Mutation Builder

某些函数需同时供 Pinia Store 和 Mutation builder 使用（如 auth 的 `login` / `logout`），先定义为纯异步函数，再用 `queryClient.getMutationCache().build()` 包装：

```typescript
// composables/auth.ts
import { apiClient } from '#/api/client';

// 纯异步函数 — 供 Store 和 Mutation builder 使用
export async function login(request: authenticationservicev1_LoginRequest) {
  return apiClient.authenticationService.Login(request);
}

export async function logout() {
  return apiClient.authenticationService.Logout({});
}

// Mutation builder — 供 Store 在非 Vue 上下文中使用
export const loginMutation = queryClient.getMutationCache().build(queryClient, {
  mutationKey: ['login'],
  mutationFn: login,
  retry: 0,
});
```

### 11.8 API 导入规范 + `generated/` 红线

**Vue Query 全局配置**（`setupVueQuery`，由 `bootstrap.ts` 行 ④ 调用）：

| 配置 | 值 | 说明 |
|---|---|---|
| `staleTime` | 60s | 数据在 60 秒内视为新鲜 |
| `retry` | false | 失败不自动重试 |
| `refetchOnWindowFocus` | false | 窗口聚焦不刷新 |
| `refetchOnReconnect` | false | 网络重连不刷新 |

**导入规范**：

```typescript
// ✅ 正确 — 业务层通过 #/api 统一入口
import { useListUsers, fetchListUsers, PaginationQuery } from '#/api';
import { type identityservicev1_User as User } from '#/api';

// ✅ 正确 — composables 内部导入 apiClient
import { apiClient } from '#/api/client';

// ❌ 错误 — 禁止直接引用 generated 路径（绕过统一入口）
import { useListUsers } from '#/api/composables/user';
import type { User } from '#/api/generated/admin/service/v1';
```

> 🚫 **红线**：`src/api/generated/` 由 `protoc-gen-typescript-http` 自动生成，**禁止手改**。任何类型缺失/错误应回到 protobuf IDL 重新生成，而非在生成层打补丁。

---

## 12. 视图/页面开发 SOP

> 跨域对接契约（baseURL / token / 401 / 刷新 / SSE / AES）详见 [§4](#4-后端对接契约重点章节)。本章聚焦视图层开发模式。

### 12.1 标准模块文件结构

```
views/app/{module}/
├── index.vue              # 列表页（VxeTable + 搜索表单）
├── {entity}-drawer.vue    # 新建/编辑 Drawer 表单
└── data.ts                # （可选）搜索表单 schema / 列配置抽离
```

如需详情页可增加 `detail/` 子目录。

### 12.2 VxeGrid 两套 Schema 核心概念（高频混淆点）

每个列表页涉及**两套独立的 Schema**，不要混淆：

| 配置项 | 作用 | 位置 |
|---|---|---|
| `formOptions.schema` | **搜索表单**（表格上方筛选区） | 使用 `#/adapter/form` 的 VbenForm 组件 |
| `gridOptions.columns` | **表格列**（数据展示区） | 使用 VxeTable 列配置 |

两者通过 `useVbenVxeGrid({ gridOptions, formOptions })` 合并为一个 Grid 组件，搜索表单的值会**自动传入** `proxyConfig.ajax.query` 的第二个参数 `formValues`——**不要手动 watch 搜索条件**。

### 12.3 搜索表单可用组件速查（`formOptions.schema`）

`component` 字段只能使用 `adapter/component/index.ts` 中通过 `globalShareState.setComponents()` 注册过的名称（详见 [§13.1](#131-组件注册机制不要绕过)）。

| component | 用途 | 关键 props |
|---|---|---|
| `Input` | 文本输入 | `placeholder`, `allowClear` |
| `InputNumber` | 数字输入 | `placeholder`, `allowClear`, `defaultValue` |
| `Select` | 下拉（本地选项） | `options`, `showSearch`, `allowClear`, `filterOption` |
| `ApiSelect` | 远程下拉 | `api`, `afterFetch`, `showSearch`, `allowClear`, `filterOption`, `immediate`, `alwaysLoad` |
| `ApiTreeSelect` | 远程树选择 | `api`, `treeDefaultExpandAll`, `labelField`, `valueField`, `childrenField`, `numberToString` |
| `RadioGroup` | 单选按钮组 | `optionType: 'button'`, `buttonStyle: 'solid'`, `options` |
| `RangePicker` | 日期范围 | `showTime`, `allowClear`, `presets` |
| `DatePicker` | 日期选择 | `placeholder`, `allowClear` |
| `Switch` | 开关 | — |
| `Textarea` | 多行文本 | `placeholder`, `allowClear` |

> **关键**：`ApiSelect` 的 `afterFetch` **必须**将 API 返回数据转为 `{ label, value }[]` 格式。`Select` 的 `options` 必须是 `{ value, label }[]`（通常从 composables 层的 computed 导出，如 `xxxStatusList`）。`filterOption` 必须提供才能支持输入搜索。

**`ApiSelect` 远程下拉示例**（角色列表）：

```typescript
{
  component: 'ApiSelect',
  fieldName: 'roleId',
  label: $t('page.user.form.role'),
  componentProps: {
    allowClear: true,
    showSearch: true,
    placeholder: $t('ui.placeholder.select'),
    filterOption: (input: string, option: any) =>
      option.label.toLowerCase().includes(input.toLowerCase()),
    afterFetch: (data: any[]) => data.map((item: any) => ({
      label: item.name,
      value: item.id,
    })),
    api: async () => {
      const result = await fetchListRoles(
        new PaginationQuery({ formValues: { status: 'ON' } }),
      );
      return result.items;
    },
  },
}
```

**`RangePicker` 日期范围**：值是 `[dayjs, dayjs]` 数组，在 `proxyConfig.ajax.query` 中需手动拆分为 `created_at__gte` / `created_at__lte` 参数。

### 12.4 表格列类型速查（`gridOptions.columns`）

| 用法 | 配置方式 | 说明 |
|---|---|---|
| 普通文本列 | `{ title, field }` | 直接显示字段值 |
| 序号列 | `{ type: 'seq', width: 50 }` | 自动生成行号 |
| 日期时间列 | `{ title, field, formatter: 'formatDateTime', width: 140 }` | `formatDateTime` 已在 `adapter/vxe-table.ts` 全局注册 |
| 状态/枚举列 | `{ title, field, slots: { default: 'slotName' } }` | 通过 Slot 渲染 Tag |
| 操作列 | `{ title, field: 'action', fixed: 'right', slots: { default: 'action' }, width: 90 }` | 编辑/删除按钮 |
| 树节点列 | `{ title, field, treeNode: true }` | 树形表格的展开列 |
| 嵌套对象 | `{ title, field: 'meta.title' }` / `{ field: 'deviceInfo.osName' }` | VxeTable 支持点号路径 |

> 普通列可选参数：`width`（固定列宽）/ `align: 'left'`（长文本建议左对齐）/ `showOverflow: 'tooltip'`（超长显示 tooltip）。
> 🚫 **禁止**在 Slot 中用 dayjs 手动格式化日期——用 `formatter: 'formatDateTime'`。

**树形表格配置**（`pagerConfig.enabled` 必须设为 `false`）：

```typescript
const gridOptions: VxeGridProps<OrgUnit> = {
  pagerConfig: { enabled: false },
  treeConfig: {
    // 方式一：扁平数据自动构建树
    parentField: 'parentId', rowField: 'id', transform: true,
    // 方式二：后端已返回树形结构
    // childrenField: 'children', rowField: 'id',
  },
  columns: [
    { title: $t('page.xxx.name'), field: 'name', treeNode: true },
    // ...
  ],
};
```

### 12.5 Slot 用法详解（高频模式）

在 `columns` 中通过 `slots: { default: 'slotName' }` 声明，在 `<template #slotName="{ row }">` 中实现。**必须使用 `a-tag` / `a-button` / `a-popconfirm` 等全局组件，禁止原生 HTML**（如 `<span style="color:red">`）。

| Slot 场景 | 渲染要点 | 颜色/名称来源 |
|---|---|---|
| 状态 Tag（最常用） | `<a-tag :color="xxxStatusToColor(row.status)">{{ xxxStatusToName(row.status) }}</a-tag>` | composables 层的 `xxxStatusToColor` / `xxxStatusToName`，从 `#/api` 导入 |
| 多值 Tag（数组字段，如角色列表） | `v-for` + `<a-tag :style="{ backgroundColor: getRandomColor(role) }">` | `getRandomColor()` from `#/utils/color` |
| 布尔 Tag（启用/禁用） | `<a-tag :color="enableBoolToColor(row.isEnabled)">{{ enableBoolToName(row.isEnabled) }}</a-tag>` | `enableBoolToColor` / `enableBoolToName` from `#/api` 的 `shared.ts` |
| 嵌套对象 | `{{ row.geoLocation.province }} {{ row.geoLocation.city }}` | 直接访问嵌套字段 |
| 带图标的树节点（菜单管理） | `<IconifyIcon :icon="row.meta?.icon" />` + `<span>{{ $t(row.meta?.title) }}</span>` | `IconifyIcon` from `@vben/icons` |
| 权限标签（多个） | `v-for` + `<a-tag :style="{ backgroundColor: getRandomColor(auth) }">{{ auth }}</a-tag>` | `normalizeAuthority()` + `getRandomColor()` |
| 操作列（固定模式） | `<a-button :icon="h(LucideFilePenLine)" @click.stop="handleEdit(row)" />` + `<a-popconfirm @confirm="handleDelete(row)">` | 图标用 `h()` 包裹，从 `@vben/icons` 导入 |
| 带详情按钮的操作列 | 在编辑按钮前加 `<a-button :icon="h(LucideInfo)" @click.stop="handleDetail(row)" />` | 同上 |
| 工具栏 `toolbar-tools` | 新建/同步/展开折叠按钮，放在 `<Grid>` 内 `<template #toolbar-tools>` | — |

**操作列标准模板**（固定模式 + 删除二次确认）：

```html
<template #action="{ row }">
  <a-button type="link" :icon="h(LucideFilePenLine)" @click.stop="handleEdit(row)" />
  <a-popconfirm
    :cancel-text="$t('ui.button.cancel')"
    :ok-text="$t('ui.button.ok')"
    :title="$t('ui.text.do_you_want_delete', { moduleName: $t('page.xxx.moduleName') })"
    @confirm="handleDelete(row)"
  >
    <a-button danger type="link" :icon="h(LucideTrash2)" />
  </a-popconfirm>
</template>
```

> 🚫 **红线**：删除前**必须**用 `<a-popconfirm>` 二次确认，禁止 `window.confirm` 或直接删除。图标**必须**用 `h()` 包裹：`:icon="h(LucideTrash2)"`，禁止直接传组件。

### 12.6 VxeGrid 全局配置参考

**基础列表页（带分页）**：

```typescript
const gridOptions: VxeGridProps<Xxx> = {
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},              // 启用分页（默认）
  rowConfig: { isHover: true }, // 行悬停高亮
  height: 'auto',               // 自适应高度
  stripe: true,                 // 斑马纹
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListXxxs(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues,
          }),
        );
      },
    },
  },
  columns: [ /* ... */ ],
};
```

**不分页列表**：`pagerConfig: { enabled: false }`（树形表格必需）。

**带 Tooltip 的配置**：

```typescript
const gridOptions: VxeGridProps<User> = {
  tooltipConfig: {
    showAll: true,
    enterable: true,
    contentMethod: ({ column, row }) => {
      if (column.field === 'roleNames') return `${row[column.field]}`;
      return null;
    },
  },
  columns: [
    { title: '角色', field: 'roleNames', slots: { default: 'role' }, showOverflow: 'tooltip' },
  ],
};
```

**Grid 事件监听**：

```typescript
import { type VxeGridListeners } from '#/adapter/vxe-table';

const gridEvents: VxeGridListeners<User> = {
  cellDblclick: ({ row }) => { handleDetail(row); },
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions, gridEvents });
```

### 12.7 Drawer 表单（`useVbenForm`）

Drawer 内表单同样使用 VbenForm 体系，组件类型与搜索表单相同（见 [§12.3](#123-搜索表单可用组件速查formoptionsschema)）。

**校验规则**（已在 `adapter/form.ts` 全局注册，自动国际化提示）：

```typescript
rules: 'required'          // 必填（输入框类）
rules: 'selectRequired'    // 必选（下拉/单选类）
```

> 🚫 **禁止**自行写 `rules: z.string().min(1)` 之类的 Zod 校验。

**默认值**通过 `defaultValue` 设置；**公共配置**：

```typescript
const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,             // 隐藏默认提交/重置按钮
  commonConfig: { componentProps: { class: 'w-full' } },  // 所有表单项宽度 100%
  schema: [ /* ... */ ],
});
```

**`xxx-drawer.vue` 模板骨架**（新建/编辑二合一）：

```vue
<script lang="ts" setup>
import { computed, ref } from 'vue';
import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';
import { notification } from 'ant-design-vue';
import { useVbenForm } from '#/adapter/form';
import { PaginationQuery, xxxStatusList, useCreateXxx, useUpdateXxx } from '#/api';

const { mutateAsync: createXxx } = useCreateXxx();
const { mutateAsync: updateXxx } = useUpdateXxx();
const data = ref();

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.xxx.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.xxx.moduleName') }),
);

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    { component: 'Input', fieldName: 'name', label: $t('page.xxx.name'),
      componentProps: { placeholder: $t('ui.placeholder.input'), allowClear: true },
      rules: 'required' },
    { component: 'RadioGroup', fieldName: 'status', label: $t('ui.table.status'),
      defaultValue: 'ON', rules: 'selectRequired',
      componentProps: { optionType: 'button', buttonStyle: 'solid', class: 'flex flex-wrap', options: xxxStatusList } },
    { component: 'Textarea', fieldName: 'remark', label: $t('ui.table.remark') },
  ],
});

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() { drawerApi.close(); },
  async onConfirm() {
    const validate = await baseFormApi.validate();
    if (!validate.valid) return;
    setLoading(true);
    const values = await baseFormApi.getValues();
    try {
      await (data.value?.create ? createXxx(values) : updateXxx({ id: data.value.row.id, values }));
      notification.success({
        message: data.value?.create ? $t('ui.notification.create_success') : $t('ui.notification.update_success'),
      });
    } catch {
      notification.error({
        message: data.value?.create ? $t('ui.notification.create_failed') : $t('ui.notification.update_failed'),
      });
    } finally {
      drawerApi.close();
      setLoading(false);
    }
  },
  onOpenChange(isOpen) {
    if (isOpen) {
      data.value = drawerApi.getData<Record<string, any>>();
      baseFormApi.setValues(data.value?.row);
      setLoading(false);
    }
  },
});

function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}
</script>

<template>
  <Drawer :title="getTitle">
    <BaseForm />
  </Drawer>
</template>
```

### 12.8 完整列表页 `index.vue` 模板骨架（精简版，保留结构）

```vue
<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';
import { h } from 'vue';
import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';
import { notification } from 'ant-design-vue';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  PaginationQuery, xxxStatusList, xxxStatusToColor, xxxStatusToName,
  useDeleteXxx, fetchListXxxs,
} from '#/api';
import { type xxxservicev1_Xxx as Xxx } from '#/api';
import { $t } from '@vben/locales';
import XxxDrawer from './xxx-drawer.vue';

const { mutateAsync: deleteXxx } = useDeleteXxx();

const formOptions: VbenFormProps = {
  collapsed: false,
  showCollapseButton: false,
  submitOnEnter: true,
  schema: [
    { component: 'Input', fieldName: 'name', label: $t('page.xxx.name'),
      componentProps: { placeholder: $t('ui.placeholder.input'), allowClear: true } },
    { component: 'Select', fieldName: 'status', label: $t('ui.table.status'),
      componentProps: { options: xxxStatusList, placeholder: $t('ui.placeholder.select'),
        allowClear: true, showSearch: true,
        filterOption: (input: string, option: any) => option.label.toLowerCase().includes(input.toLowerCase()) } },
  ],
};

const gridOptions: VxeGridProps<Xxx> = {
  toolbarConfig: { custom: true, export: true, refresh: true, zoom: true },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: { isHover: true },
  height: 'auto',
  stripe: true,
  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        return await fetchListXxxs(
          new PaginationQuery({ paging: { page: page.currentPage, pageSize: page.pageSize }, formValues }),
        );
      },
    },
  },
  columns: [
    { title: $t('page.xxx.name'), field: 'name' },
    { title: $t('ui.table.status'), field: 'status', slots: { default: 'status' }, width: 95 },
    { title: $t('ui.table.createdAt'), field: 'createdAt', formatter: 'formatDateTime', width: 140 },
    { title: $t('ui.table.action'), field: 'action', fixed: 'right', slots: { default: 'action' }, width: 90 },
  ],
};

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: XxxDrawer,
  onOpenChange(isOpen: boolean) {
    if (!isOpen) gridApi.reload();
  },
});

function openDrawer(create: boolean, row?: any) {
  drawerApi.setData({ create, row });
  drawerApi.open();
}
function handleCreate() { openDrawer(true); }
function handleEdit(row: any) { openDrawer(false, row); }
async function handleDelete(row: any) {
  try {
    await deleteXxx(row.id);
    notification.success({ message: $t('ui.notification.delete_success') });
    await gridApi.reload();
  } catch {
    notification.error({ message: $t('ui.notification.delete_failed') });
  }
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.xxx.moduleName')">
      <template #toolbar-tools>
        <a-button class="mr-2" type="primary" @click="handleCreate">
          {{ $t('page.xxx.button.create') }}
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag :color="xxxStatusToColor(row.status)">{{ xxxStatusToName(row.status) }}</a-tag>
      </template>
      <template #action="{ row }">
        <a-button type="link" :icon="h(LucideFilePenLine)" @click.stop="handleEdit(row)" />
        <a-popconfirm
          :cancel-text="$t('ui.button.cancel')" :ok-text="$t('ui.button.ok')"
          :title="$t('ui.text.do_you_want_delete', { moduleName: $t('page.xxx.moduleName') })"
          @confirm="handleDelete(row)">
          <a-button danger type="link" :icon="h(LucideTrash2)" />
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
```

### 12.9 Vben 框架 API 速查

| API | 关键方法 | 说明 |
|---|---|---|
| **Page** | `<Page auto-content-height>` 必须包裹 | 从 `@vben/common-ui` 导入。🚫 禁止用 `<div>` 替代 |
| **Grid** | `gridApi.reload()`（删除/编辑后刷新）/ `gridApi.grid`（VxeTable 实例） | `useVbenVxeGrid` 返回 `[Grid, gridApi]`。`gridApi.grid?.setAllTreeExpand(true/false)` 展开/折叠树节点 |
| **Drawer** | `drawerApi.open()` / `close()` / `setData({create,row})` / `getData<T>()` / `setState({loading})` | `useVbenDrawer` 返回 `[Drawer, drawerApi]` |
| **Form** | `formApi.getValues()` / `setValues(obj)` / `validate()`（返回 `{valid}`）/ `resetForm()` | `useVbenForm` 返回 `[Form, formApi]` |
| **Notification** | `notification.success/error({ message: $t('ui.notification.xxx') })` | 从 `ant-design-vue` 导入。🚫 禁止 `alert()` / `ElMessage` |

> **预定义 i18n key**：`ui.notification.create_success` / `update_success` / `delete_success` 及对应 `_failed` 版本。

---

## 13. 新建业务模块 Checklist + 导入规范 + 常见错误

> 跨域对接契约（baseURL / token / 401 / 刷新 / SSE / AES）详见 [§4](#4-后端对接契约重点章节)。

### 13.1 组件注册机制（不要绕过）

框架有**两套组件注册体系**，分别用于不同场景，**不要绕过**：

**1. VbenForm 组件（schema 中使用）**——定义在 `adapter/component/index.ts`，通过 `globalShareState.setComponents()` 注册（`globalShareState` 来自 `@vben-core/shared`，是 VbenForm 组件注册核心）。`schema` 的 `component` 字段**只能使用这些注册过的名称**：

```
Input, InputNumber, InputPassword, Select, ApiSelect, TreeSelect,
ApiTreeSelect, RadioGroup, Checkbox, CheckboxGroup, Switch, DatePicker,
RangePicker, TimePicker, Textarea, Upload, Editor, IconPicker, AutoComplete,
Mentions, Rate, Divider, Space, DefaultButton, PrimaryButton, ApiTree
```

**2. Template 全局组件（template 中使用）**——定义在 `registerGlobComp.ts`，通过 `app.use()` 全局注册。在 template 中**直接用 `a-*` 前缀**：

```
<a-button>, <a-tag>, <a-popconfirm>, <a-input>, <a-select>,
<a-tree>, <a-table>, <a-dropdown>, <a-menu>, <a-card>, <a-space>,
<a-switch>, <a-tabs>, <a-divider>, <a-layout>
```

> 🚫 **禁止**：`import { Tag, Button } from 'ant-design-vue'` 然后在 template 中用 `<Tag>` 或 `<Button>`。

### 13.2 配置驱动模式（不要自己写逻辑）

| 场景 | 配置方式 | 不要做 |
|---|---|---|
| 表格列日期格式化 | `formatter: 'formatDateTime'` | Slot 中用 dayjs 格式化 |
| 表单必填校验 | `rules: 'required'` / `'selectRequired'` | 用 Zod 或自定义校验函数 |
| 列表数据加载 | `proxyConfig.ajax.query` | 手动 watch + ref + async function |
| 分页 | `pagerConfig: {}` | 手动管理分页状态 |
| 表格刷新 | `gridApi.reload()` | 手动重新请求数据 |
| 表单赋值/取值 | `baseFormApi.setValues()` / `getValues()` | 直接操作 DOM 或 ref |
| 表单校验 | `baseFormApi.validate()` | 手动检查每个字段 |

### 13.3 目录结构速查

```
apps/admin/src/
├── api/                  # API 层（两层架构，见 §11）
│   ├── generated/        # ← protobuf 自动生成，禁止手改
│   ├── client.ts         # ← ApiClient 单例
│   └── composables/      # ← Vue Query hooks：use*/fetch*/枚举工具
├── adapter/              # VbenForm + VxeTable 适配器配置
├── router/routes/modules/# ← 路由模块（按功能拆分）
├── stores/               # Pinia 状态管理
├── views/app/            # 业务页面（按功能模块组织）
├── locales/langs/        # i18n：zh-CN/ + en-US/（enum/menu/page/ui.json）
└── transport/rest/       # HTTP 传输层（PaginationQuery, requestApi）
```

### 13.4 关键约定（必须遵守）

**数据层约定**：

1. **禁止直接引用 `#/api/generated/` 路径**——业务层通过 `#/api` 统一入口导入
2. **composables 直接使用 `apiClient`**——导入 `apiClient` from `#/api/client`，调用 `apiClient.xxxService.Method()`
3. **组件内用 `use*` hooks，组件外（Store/路由守卫）用 `fetch*` 函数**
4. **更新操作只传变化字段**——`useUpdate*` 内部自动生成 `updateMask`
5. **Pinia Store 中不可依赖 `useRouter()`**——Store 初始化时路由可能未就绪
6. **所有列表查询统一使用 `PaginationQuery`**

**Vben 框架强规约**：

7. **表单组件必须使用注册名**——`schema` 中 `component` 只能用 `adapter/component/index.ts` 注册的名称（如 `Input`、`Select`、`ApiSelect`），不要用 `AInput` / `ASelect` 或原生 HTML 标签
8. **Template 中使用 `a-*` 前缀**——Ant Design Vue 组件已全局注册，直接用 `<a-button>` / `<a-tag>` / `<a-popconfirm>`
9. **图标在 `:icon` prop 中必须用 `h()` 渲染**——`:icon="h(LucideFilePenLine)"`，图标从 `@vben/icons` 导入
10. **日期列用 `formatter: 'formatDateTime'`**——不要在 Slot 中用 dayjs 手动格式化
11. **表单校验用内置规则名**——`rules: 'required'` 或 `'selectRequired'`，不要用 Zod 表达式
12. **删除操作必须二次确认**——使用 `<a-popconfirm>`，不要用 `window.confirm` 或直接删除
13. **页面必须用 `<Page auto-content-height>` 包裹**——不要用 `<div>` 替代
14. **消息提示用 `notification`**——从 `ant-design-vue` 导入，不要用 `alert()` 或 `ElMessage`

**通用约定**：

15. **国际化文本不硬编码**——使用 `$t()` 引用 locales 文件中的 key
16. **使用严格相等运算符 `===`**——禁止使用 `==`

### 13.5 导入路径约定

| 前缀 | 指向 | 用途 |
|---|---|---|
| `#/` | `apps/admin/src/` | 应用内模块（`#/api` / `#/adapter` / `#/layouts` / `#/locales` / `#/views` / `#/transport` / `#/router` / `#/stores`） |
| `@vben/` | `packages/effects/*` + `packages/` 顶层 | 框架业务耦合层（`@vben/common-ui` / `@vben/locales` / `@vben/icons` / `@vben/access` / `@vben/hooks` / `@vben/layouts` / `@vben/stores` / `@vben/plugins` / `@vben/request`） |
| `@vben-core/` | `packages/@core/*` | 框架核心（无业务、可独立发 npm：`@vben-core/shared` / `form-ui` / `preferences` / `shadcn-ui` 等） |

```typescript
// API 导入 — 统一通过 #/api 入口
import { useListUsers, PaginationQuery, userStatusToName } from '#/api';
import { type identityservicev1_User as User } from '#/api';   // 类型也通过 #/api（re-export 了 generated 类型）

// 适配器导入
import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';

// 布局与通用组件（@vben/）
import { Page, useVbenDrawer } from '@vben/common-ui';

// 国际化（@vben/）
import { $t } from '@vben/locales';

// 图标（lucide，@vben/）
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

// 消息提示
import { notification } from 'ant-design-vue';
```

### 13.6 新建业务模块 Checklist（Step 1-6）

```
- [ ] Step 1: 确认 generated 层已有类型（protobuf 已生成）
- [ ] Step 2: 创建 composables 层（src/api/composables/xxx.ts）— 见 §11.4
- [ ] Step 3: 注册导出（composables/index.ts 追加 export * from './xxx'）
- [ ] Step 4: 添加 i18n 翻译（zh-CN + en-US 的 enum/menu/page.json）
- [ ] Step 5: 创建路由模块（router/routes/modules/app/xxx.ts）
- [ ] Step 6: 创建视图页面（views/app/xxx/）— 见 §12.1
```

**Step 1：确认 generated 类型**——确保 `src/api/generated/admin/service/v1` 中包含目标模块的：类型定义 `xxxservicev1_EntityName` / 请求响应类型 / ApiClient 中已有 `xxxService` getter。类型缺失应回到 protobuf IDL 重新生成，**禁止手改 generated**。

**Step 4：i18n 国际化**——在四个 JSON 文件中添加对应 key：

| 文件 | 用途 | key 前缀示例 |
|---|---|---|
| `zh-CN/enum.json` | 枚举翻译 | `"enum.xxx.status.NORMAL": "正常"` |
| `zh-CN/menu.json` | 菜单名称 | `"menu.xxx.moduleName": "模块名"` |
| `zh-CN/page.json` | 页面文本 | `"page.xxx.name": "名称"` |
| `zh-CN/ui.json` | 通用 UI 文本 | 已有通用 key（`ui.notification.*` / `ui.button.*` / `ui.table.*`），通常无需修改 |

`en-US/` 目录下同步添加英文翻译。

**Step 5：路由配置模板**（新建 `router/routes/modules/app/xxx.ts`）：

```typescript
import type { RouteRecordRaw } from 'vue-router';
import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

const routes: RouteRecordRaw[] = [
  {
    path: '/xxx',
    name: 'XxxManagement',
    component: BasicLayout,
    redirect: '/xxx/list',
    meta: {
      order: 3001,           // 菜单排序
      icon: 'lucide:xxx',    // lucide 图标
      title: $t('menu.xxx.moduleName'),
      authority: ['sys:platform_admin', 'sys:tenant_manager'],
    },
    children: [
      {
        path: 'list',
        name: 'XxxList',
        meta: {
          title: $t('menu.xxx.list'),
          authority: ['sys:platform_admin'],
        },
        component: () => import('#/views/app/xxx/index.vue'),
      },
    ],
  },
];
export default routes;
```

### 13.7 常见错误与纠正

| 错误做法 | 正确做法 |
|---|---|
| 原生 `<span style="color:red">正常</span>` | `<a-tag :color="statusToColor(row.status)">` |
| `window.confirm('确定删除?')` | `<a-popconfirm>` |
| 原生 `<button>` | `<a-button type="primary/link">` |
| Slot 中 `dayjs(row.createdAt).format(...)` | `formatter: 'formatDateTime'` |
| `rules: z.string().min(1, '不能为空')` | `rules: 'required'` 或 `'selectRequired'` |
| Slot 中 `v-if` 硬编码颜色 | composables 层的 `xxxToColor()` |
| `import { Tag } from 'ant-design-vue'` 后用 `<Tag>` | 直接用 `<a-tag>`（全局注册） |
| `<div>` 包裹页面 | `<Page auto-content-height>` |
| `ref(false)` 管理 loading | `drawerApi.setState({ loading })` |
| `alert()` / `ElMessage` 提示 | `notification` from `ant-design-vue` |
| `component: 'AInput'` / `component: 'a-input'` | `component: 'Input'`（注册名，见 §13.1） |
| 手动 watch 搜索条件重新请求 | 框架自动关联 `formValues` |
| `:icon="LucideTrash2"` 直接传组件 | `:icon="h(LucideTrash2)"` 用 h() 包裹 |
| `ref` + `watch` 管理列表数据 | `proxyConfig.ajax.query` + `PaginationQuery` |
| 直接 import `#/api/generated/...` | 通过 `#/api` 统一入口 |

---

