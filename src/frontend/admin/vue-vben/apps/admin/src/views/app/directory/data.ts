import type { DirectoryOptions, Resource, Row } from './model';

import type { OrgTree } from '#/api/composables/enterprise-org';

import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue';

import { useAccessStore, useUserStore } from '@vben/stores';

import { listDirectory } from '#/api/composables/directory';
import { enterpriseOrg } from '#/api/composables/enterprise-org';
import { listDefinitions } from '#/api/composables/enterprise-roles';

import { organizationAccess } from '../opm/org_unit/book-root';
import { enabledHistory, historyPage } from '../opm/org_unit/history';
import { editorAllowed, positionQuery } from '../opm/user/list/editor';
import {
  definitionPage,
  enabledDefinitions,
} from '../permission/role/definitions';
import { businessAccess, memberAccess } from './capabilities';
import { pageTotal } from './model';

// 列表只请求当前资源需要、且当前会话有权查看的关联候选。
const links: Record<Resource, (keyof DirectoryOptions)[]> = {
  org: ['org', 'user'],
  position: ['org'],
  user: ['org', 'role', 'position'],
  role: ['permission'],
};
function blank(): DirectoryOptions {
  return { org: [], position: [], user: [], role: [], permission: [] };
}

// 目录错误遵循共享客户端已解包的 Kratos 错误体。
export function status(error: unknown) {
  return Number((error as { code?: number } | null)?.code);
}

// 成功空集与筛选无匹配分别说明可见范围，不推断企业对象总数。
export function directoryEmptyMessage(filtered: boolean, limited: boolean) {
  if (filtered) return 'emptyScoped';
  return limited ? 'scopeOnly' : 'empty';
}

// 用户切换筛选条件时，仅最近一次查询能更新数据和计数。
export function useDirectory(kind: Resource) {
  const access = useAccessStore();
  const account = useUserStore();
  // 企业工作台的业务操作与通用成员管理分别按权限开放。
  const workspace = computed(() =>
    access.accessCodes.includes('hcm:directory:workspace'),
  );
  const business = computed(() => businessAccess(access.accessCodes, kind));
  const enterpriseUser = computed(
    () => kind === 'user' && editorAllowed(access.accessCodes),
  );
  const has = (name: string, verb = 'read') =>
    access.accessCodes.includes(`directory:${name}:${verb}`);
  const failure = ref('');
  // 单用户核查还需管理员的角色维护能力，不能从普通资料读取权限推断。
  const canInspectAccess = computed(
    () =>
      enterpriseUser.value &&
      !failure.value &&
      access.accessCodes.includes('hcm:role:manage'),
  );
  const bookRole = computed(
    () => kind === 'role' && access.accessCodes.includes('hcm:books:enabled'),
  );
  // 选账前不调用企业角色接口，缺少管理资格时仅开放详情。
  const definitions = computed(
    () => kind === 'role' && enabledDefinitions(access.accessCodes),
  );
  const roleKind = ref('');
  const roleState = ref('');
  const canManage = computed(
    () =>
      definitions.value &&
      !failure.value &&
      has('role', 'write') &&
      access.accessCodes.includes('hcm:role:manage'),
  );
  const members = computed(() =>
    memberAccess(access.accessCodes, Number(account.userInfo?.id)),
  );
  const loading = ref(false);
  const rows = shallowRef<Row[]>([]);
  const total = ref(pageTotal());
  const roots = ref('0');
  const options = shallowRef(blank());
  // 只有企业当日可以选择核准事项，历史日禁止所有写操作。
  const history = shallowRef<
    {
      historyAllowed?: boolean;
      leadersVisible?: boolean;
      limited?: boolean;
    } & OrgTree
  >();
  const businessDay = ref('');
  const canReview = computed(
    () =>
      !!history.value?.today &&
      history.value.day === history.value.today &&
      !!history.value.guardVersion &&
      enabledHistory(access.accessCodes) &&
      !failure.value &&
      !loading.value,
  );
  // 搜索结果可能只有一个部门，识别企业根时使用未筛选的组织候选。
  const orgAccess = computed(() =>
    organizationAccess(access.accessCodes, options.value.org),
  );
  const writable = computed(
    () =>
      !failure.value &&
      (kind === 'org'
        ? !history.value && orgAccess.value.writable && !loading.value
        : has(kind) && has(kind, 'write')),
  );
  // 选账后只有系统管理员看得到全部用户，其他人只看本人获准的组织，页面按这一项收窄。
  const scoped = computed(
    () =>
      kind === 'user' &&
      orgAccess.value.books &&
      !access.accessCodes.includes('hcm:account:manage'),
  );
  const branch = ref<number>();
  const keyword = ref('');
  const page = ref(1);
  const size = ref(10);
  let version = 0;

  // 搜索时在服务端限定关键词，再将同一批可见目录关系关联到筛选后的角色。
  async function rolePage(current: number, count: number) {
    const filter = {
      keyword: keyword.value.trim(),
      kind: roleKind.value,
      state: roleState.value,
      page: current,
      size: count,
    };
    const [list, directory] = await Promise.all([
      listDefinitions(filter.keyword),
      listDirectory('role', { all: true, keyword: filter.keyword }),
    ]);
    return {
      ...definitionPage(list, directory.items ?? [], filter),
      rootCount: undefined,
    };
  }

  // 未授权及错误状态均不展示上一次成功查询的任何计数和候选。
  function clear(reason: string) {
    version++;
    history.value = undefined;
    if (reason === 'denied') businessDay.value = '';
    rows.value = [];
    options.value = blank();
    total.value = pageTotal();
    roots.value = '0';
    failure.value = reason;
    loading.value = false;
  }

  // 仅编辑需要的权限树和负责人列表随授权读取。
  async function choices(filtered: boolean) {
    const keys = links[kind].filter((k) =>
      k === 'permission' ? has('role', 'write') : has(k),
    );
    if (kind === 'role' && branch.value && has('org')) keys.push('org');
    const result = blank();
    await Promise.all(
      keys.map(async (k) => {
        if (k === kind && (!filtered || !has(kind, 'write'))) return;
        if (kind === 'org' && k === 'user' && !has(kind, 'write')) return;
        // 从组织进入时只用同日获权范围，不能凭通用事业部类型推断门店。
        if (kind === 'role' && k === 'org' && bookRole.value) {
          const tree = await readBranch();
          if (tree.managed) {
            result.org = historyPage(tree, '').org;
            return;
          }
        }
        const pageItems = await listDirectory(
          k,
          positionQuery(kind, k, orgAccess.value.books),
        );
        result[k] = pageItems.items ?? [];
      }),
    );
    return result;
  }

  // 业务日按企业时区确定，回到今天时不使用浏览器本地时钟。
  function observe(day = '') {
    businessDay.value = day;
    return load();
  }

  // 只读投影不拼接管理响应。兼容原展示组件所需的空字段。
  async function readBranch() {
    const visible = await enterpriseOrg.ReadVisibleTree({
      day: businessDay.value,
    });
    return {
      ...visible,
      guardVersion: undefined,
      facts: undefined,
      differences: undefined,
      approvals: undefined,
    };
  }

  // 先探测本企业是否已切换，服务失败不得绕回通用写入口。
  async function readTree(token: number, filter: string) {
    const tree = enabledHistory(access.accessCodes)
      ? {
          ...(await enterpriseOrg.ReadTree({ day: businessDay.value })),
          leadersVisible: has('user'),
          historyAllowed: true,
          limited: false,
        }
      : await readBranch();
    // 迟到答复连旧版候选也不得触发。
    if (token !== version) return true;
    if (!tree.managed) return false;
    const result = historyPage(tree, filter);
    history.value = tree;
    rows.value = result.rows;
    options.value = { ...blank(), org: result.org };
    total.value = pageTotal(String(result.rows.length));
    roots.value = result.roots;
    return true;
  }

  // 组织页以整棵授权树渲染，其他三页走服务端分页。
  async function load(current = 1, count = size.value) {
    if (
      !has(kind) ||
      ((bookRole.value ||
        kind === 'user' ||
        (kind === 'org' && orgAccess.value.books)) &&
        access.accessCodes.includes('hcm:books:required'))
    )
      return clear('denied');
    const token = ++version;
    loading.value = true;
    failure.value = '';
    page.value = current;
    size.value = count;
    const query = {
      keyword: keyword.value.trim(),
      orgUnitId: kind === 'role' ? undefined : branch.value,
      all: kind === 'org',
      page: current,
      pageSize: count,
    };
    try {
      // 已接入企业不并发请求通用目录的负责人及当日候选，避免污染历史。
      if (
        kind === 'org' &&
        orgAccess.value.books &&
        (await readTree(token, query.keyword))
      )
        return;
      const [result, values] = await Promise.all([
        definitions.value
          ? rolePage(current, count)
          : listDirectory(kind, query),
        choices(Boolean(query.keyword)),
      ]);
      if (token !== version) return;
      if (
        branch.value &&
        ['position', 'role', 'user'].includes(kind) &&
        !values.org.some((n) => n.id === branch.value)
      )
        return clear('denied');
      // 删除最后一条或筛选条件收窄时定位到有效页。
      if (definitions.value && current > 1 && !result.items?.length) {
        await load(Math.max(1, Math.ceil(Number(result.total) / count)), count);
        return;
      }
      history.value = undefined;
      rows.value = result.items ?? [];
      if (kind === 'org' && !query.keyword) values.org = rows.value;
      options.value = values;
      total.value = pageTotal(result.total);
      roots.value = result.rootCount ?? '0';
    } catch (error) {
      if (token === version)
        clear(status(error) === 403 ? 'denied' : 'failure');
    } finally {
      if (token === version) loading.value = false;
    }
  }

  // 点击父级表示上级及全部下级，切换分支从第一页开始。
  function select(id?: number) {
    branch.value = id;
    void load();
  }
  // 切换登录人、选账或收权时，旧页面和正在处理的预览均失效。
  if (
    kind === 'role' ||
    kind === 'user' ||
    kind === 'org' ||
    kind === 'position'
  ) {
    watch(
      [
        () => orgAccess.value.books,
        () => account.userInfo,
        () => access.accessCodes.join(' '),
      ],
      ([current], [previous]) => {
        if (current || previous) clear('denied');
      },
    );
  }
  onBeforeUnmount(() => {
    version++;
  });
  return {
    branch,
    businessDay,
    bookRole,
    business,
    definitions,
    enterpriseUser,
    roleKind,
    roleState,
    canManage,
    canInspectAccess,
    canReview,
    clear,
    failure,
    history,
    keyword,
    load,
    loading,
    members,
    observe,
    options,
    orgAccess,
    page,
    roots,
    rows,
    scoped,
    select,
    size,
    total,
    workspace,
    writable,
    has,
  };
}
