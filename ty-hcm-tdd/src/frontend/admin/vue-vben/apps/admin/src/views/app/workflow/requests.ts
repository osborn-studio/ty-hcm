// 固定表单装配与请求号管理。当前人员、审批路径和委托永远从服务端获取。
import type {
  WorkAction,
  WorkChoice,
  WorkFile,
  WorkForm,
  WorkItem,
  WorkQuery,
} from '#/api/composables/enterprise-workflow';

// 旧编辑器只承接原有 CREATE、MOVE，组织页新业务保持服务端原稿。
export function legacyBusiness(business?: string) {
  return business === 'CREATE' || business === 'MOVE';
}

// 只发送申请可编辑字段。冻结的目标不能靠修改页面数据绕开服务端核对。
export function draft(s: WorkChoice): WorkForm {
  const move = s.business === 'MOVE';
  return {
    business: s.business,
    objectId: s.id,
    evidenceId: '',
    fields: undefined,
    guardVersion: undefined,
    clearLeader: undefined,
    organization: {
      action: s.business,
      approvalId: undefined,
      mergeId: undefined,
      leaderId: undefined,
      orgId: move ? s.orgId : undefined,
      parentId: move ? undefined : s.orgId,
      name: move ? s.name : '',
      code: move ? s.code : '',
      kind: move ? 'STORE' : 'DEPARTMENT',
      brand: move ? '' : s.brand,
      effectiveOn: '',
      reason: '',
    },
  };
}

// 原单号始终使用十进制字符串。
export function lookup(item: Partial<WorkItem>, requestKey = ''): WorkQuery {
  return { caseId: item.caseId, revision: item.revision, requestKey };
}

// 预览和确认复用同一请求号。
export function request(
  action: string,
  row?: WorkItem,
  reason = '',
  form?: WorkForm,
): WorkAction {
  return {
    action,
    caseId: row?.caseId,
    revision: row?.revision,
    version: row?.version,
    executionVersion: row?.executionVersion,
    generation: row?.generation,
    form,
    reason,
    requestKey: crypto.randomUUID(),
    proof: undefined,
  };
}

// 下载仅接受服务端本次审计成功的文本附件。
export function download(file: WorkFile) {
  if (
    !file.auditId ||
    !file.filename ||
    !file.content ||
    !/^org-\d+-\d+\.txt$/u.test(file.filename)
  )
    throw new Error('Invalid workflow file');
  const bytes = Uint8Array.from(
    atob(file.content),
    (c) => c.codePointAt(0) ?? 0,
  );
  const link = document.createElement('a');
  link.href = URL.createObjectURL(
    new Blob([bytes], { type: 'text/plain;charset=utf-8' }),
  );
  link.download = file.filename;
  try {
    link.click();
  } finally {
    URL.revokeObjectURL(link.href);
  }
}

// 差异展示使用业务标签键，不直接暴露存储字段名。
function differenceKey(key: string) {
  if (key === 'parentId') return 'parent';
  if (key === 'leaderId') return 'leader';
  if (key === 'mergeId') return 'merge';
  return key;
}

// 负责人零值表示未配置或明确清空，不作为人员编号展示。
function differenceValue(key: string, value: unknown) {
  if (key === 'leaderId' && !value) return '';
  return String(value ?? '');
}

// 当前版本的可编辑内容与历史版本逐项核对。
export function differences(old?: WorkForm, next?: WorkForm) {
  if (!old || !next) return [];
  const fields = [
    'name',
    'code',
    'brand',
    'kind',
    'parentId',
    'leaderId',
    'mergeId',
    'effectiveOn',
    'reason',
  ] as const;
  const result = fields.map((key) => ({
    key: differenceKey(key),
    before: differenceValue(key, old.organization?.[key]),
    after: differenceValue(key, next.organization?.[key]),
  }));
  result.push({
    key: 'proof',
    before: old.evidenceId ?? '',
    after: next.evidenceId ?? '',
  });
  return result.filter((v) => v.before !== v.after);
}
