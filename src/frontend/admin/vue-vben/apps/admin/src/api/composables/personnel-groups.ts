// 映射已发布的管理端方法，保留生成类型，不在页面复制请求定义。
import type { ApiClient } from '../generated/hcm/admin/service/v1';

import { clearPersonnel, personnelGuard } from '../../stores/personnel';
import { PaginationQuery } from '../../transport/rest/pagination';
import { personnelFailure } from './personnel';

// ProtoJSON 可省略的请求字段不必逐项填写 undefined。
type Calls<T> = {
  [K in keyof T]: T[K] extends (request: infer R) => Promise<infer V>
    ? (request: Partial<R>) => Promise<V>
    : never;
};

// 请求前检查对象，响应返回前重新核对页面代次。
async function invoke(
  call: (request: object) => Promise<unknown>,
  request: object,
  method: string,
) {
  const check = personnelGuard();
  if (!request || typeof request !== 'object' || Array.isArray(request))
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  try {
    const reply = await call(request);
    check();
    return reply;
  } catch (error) {
    check();
    // 失权与记录不可见时同步清场，失败仍交由调用页处理。
    const code = personnelFailure(error);
    // 单份本人材料被拒不能推断原单失权，由本人页回读后判断。
    const denied = code === 403 || code === 404;
    if (code === 401 || (denied && method !== 'UploadMyEntryPhoto'))
      clearPersonnel();
    throw error;
  }
}

// 生成客户端的方法已绑定传输，不保存查询、材料和响应。
function group<T extends object>(methods: T): Calls<T> {
  return Object.fromEntries(
    Object.entries(methods).map(([name, call]) => [
      name,
      (request: object) => invoke(call, request, name),
    ]),
  ) as Calls<T>;
}

// 统一使用框架分页，按每个契约选择条数字段。
export function personnelPaging(
  paging: PaginationQuery['paging'] = {},
  key: 'pageSize' | 'size' = 'pageSize',
) {
  const { page = 1, pageSize = 20 } =
    new PaginationQuery({ paging }).paging ?? {};
  // 防止分页退化为无界查询。
  if (
    !Number.isSafeInteger(page) ||
    page < 1 ||
    !Number.isInteger(pageSize) ||
    pageSize < 1 ||
    pageSize > 100
  )
    throw Object.assign(new Error('PER_INVALID'), { code: 400 });
  return key === 'size' ? { page, size: pageSize } : { page, pageSize };
}

// 日名册、共用资料、档案和录入在职员工。
function roster(c: ApiClient) {
  const p = c.enterprisePersonnel;
  return group({
    ...c.personnelDaily,
    ...c.personnelProfile,
    ...c.personnelRecords,
    ...c.personnelOpening,
    ...c.personnelOpeningPage,
    // 复用原有名单、备注和导出。
    PersonnelRoster: p.PersonnelRoster,
    PersonnelDetail: p.PersonnelDetail,
    PersonnelCapabilities: p.PersonnelCapabilities,
    SavePersonnelNote: p.SavePersonnelNote,
    PersonnelPayrollPreview: p.PersonnelPayrollPreview,
    CreatePersonnelExport: p.CreatePersonnelExport,
    PersonnelExportProgress: p.PersonnelExportProgress,
    DownloadPersonnelExport: p.DownloadPersonnelExport,
  });
}

// 发起、草稿、新旧名单导入和回查。停用的旧发起动作不再开放。
function entry(c: ApiClient) {
  const p = c.enterprisePersonnel;
  return group({
    ...c.personnelPreparation,
    ...c.personnelPageDraft,
    ...c.personnelIssue,
    ...c.personnelIntake,
    ...c.personnelLegacy,
    ...c.personnelReissue,
    ListPersonnelEntries: c.personnelPages.ListPersonnelEntries,
    ...batchFiles(p),
  });
}

// 文件与存量批次操作。
function batchFiles(p: ApiClient['enterprisePersonnel']) {
  return {
    ReadPersonnelDraft: p.ReadPersonnelDraft,
    VoidPersonnelDraft: p.VoidPersonnelDraft,
    UploadPersonnelMaterial: p.UploadPersonnelMaterial,
    DownloadPersonnelMaterial: p.DownloadPersonnelMaterial,
    // 存量批次按人组选择并回查。
    PersonnelImportGroups: p.PersonnelImportGroups,
    PersonnelImportSelect: p.PersonnelImportSelect,
    PersonnelImportConfirm: p.PersonnelImportConfirm,
    PersonnelImportTemplate: p.PersonnelImportTemplate,
    UploadPersonnelImport: p.UploadPersonnelImport,
    PersonnelImportProgress: p.PersonnelImportProgress,
    PersonnelImportReport: p.PersonnelImportReport,
  };
}

// 工作台包含同名核对、审批对照和受阻单据。
function approval(c: ApiClient) {
  const p = c.enterprisePersonnel;
  return group({
    ...c.personnelPageCompare,
    ...c.personnelReassignment,
    ...c.nameReview,
    PersonnelApprovalDesk: p.PersonnelApprovalDesk,
    PreviewPersonnelApproval: p.PreviewPersonnelApproval,
    ChangePersonnelApproval: p.ChangePersonnelApproval,
    PersonnelRules: p.PersonnelRules,
  });
}

// 分页查询与修订复用同一套生成方法。
function changes(c: ApiClient) {
  const { SavePersonnelPageRevision, VoidPersonnelPageRevision } =
    c.personnelPageDraft;
  const revision = { SavePersonnelPageRevision, VoidPersonnelPageRevision };
  return {
    ...moveAndExit(c, revision),
    fields: group({ ...c.personnelStewards, ...c.personnelFields }),
  };
}

// 归类需修订的单据。
type Revision = Pick<
  ApiClient['personnelPageDraft'],
  'SavePersonnelPageRevision' | 'VoidPersonnelPageRevision'
>;

// 只复用两个修订方法，不暴露入职草稿。
function moveAndExit(c: ApiClient, revision: Revision) {
  return {
    // 异动、离职和权限维护。
    move: group({
      ...revision,
      ...c.personnelMove,
      ...c.personnelRelation,
      ...c.personnelAssignment,
      ListPersonnelMoves: c.personnelPages.ListPersonnelMoves,
    }),
    // 交接事项归入离职组。
    exit: group({
      ...revision,
      ...c.personnelExit,
      ...c.personnelFollowup,
      ListPersonnelExits: c.personnelPages.ListPersonnelExits,
    }),
  };
}

// 本人、经办核验和到岗确认按办理阶段分组。
export function createPersonnelGroups(c: ApiClient) {
  return {
    roster: roster(c),
    entry: entry(c),
    approval: approval(c),
    // 专用会话与普通员工复用本人接口。
    self: group({
      ...c.personnelActivation,
      ...c.personnelEntry,
      ...c.personnelSelf,
      // 在职后的本人资料，只读且不带条件。
      ...c.personnelMyProfile,
    }),
    verify: group(c.personnelVerify),
    arrival: group({ ...c.personnelArrival, ...c.personnelReschedule }),
    ...changes(c),
  };
}

// 从生成返回值推导行类型，业务页无需引用生成目录。
export type PersonnelGroups = ReturnType<typeof createPersonnelGroups>;
export type PersonnelResult<T extends (...args: never[]) => unknown> = Awaited<
  ReturnType<T>
>;
