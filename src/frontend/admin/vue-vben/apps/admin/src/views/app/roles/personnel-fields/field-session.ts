import type { FieldColumn, FieldPreview } from './field-matrix';

// 资料权限编辑会话只保留当前公司的矩阵草稿、预览依据和修改原因。
import type { PersonnelGroups } from '#/api';

import { personnelFailure, personnelMessage } from '#/api';

// 生成请求类型由统一人事入口推导，页面不复制接口定义。
type FieldsApi = PersonnelGroups['fields'];
type FieldScope = { companyKey: string; orgId?: number };
type FieldChange = Parameters<FieldsApi['PreviewFieldMatrix']>[0];

// 克隆单元格，避免服务端快照被本地编辑污染。
function copyColumns(rows: FieldColumn[] = []) {
  return rows.map((row) => ({ ...row, cells: { ...row.cells } }));
}

// 预览和保存必须对应同一份矩阵及模式。
function signature(rows: FieldColumn[], mode: string) {
  return JSON.stringify({ rows, mode });
}

// 同次保存重试沿用请求号，冲突后作废旧凭证并保留草稿。
export class FieldSession {
  private readonly api: FieldsApi; // 已验收的资料权限接口
  private previewSignature = ''; // 本次预览对应的草稿指纹
  private sequence = 0; // 范围代次，丢弃迟到响应
  busy = false; // 防止连点和重复提交
  draft: FieldColumn[] = []; // 当前未保存矩阵
  issue = ''; // 本地化提示键
  mode = 'INHERIT'; // 沿用或独立设置
  previewData?: FieldPreview; // 差异、影响范围和保存凭证
  reason = ''; // 修改原因，失败时保留
  requestKey = ''; // 草稿对应的保存请求号
  saveMessage = ''; // 只保留统一人事入口的本地化提示
  source?: FieldPreview; // 最近一次读取的服务端设置

  // 注入真实分组，测试只替换传输方法。
  constructor(api: FieldsApi) {
    this.api = api;
  }

  // 成功回执成为新的唯一服务端快照。
  private accept(result: FieldPreview) {
    this.source = result;
    this.draft = copyColumns(result.data);
    this.mode = result.mode ?? 'INHERIT';
    this.previewData = undefined;
    this.previewSignature = '';
    this.requestKey = crypto.randomUUID();
    this.reason = '';
    this.issue = '';
  }

  // 在办阻断和正常预览都保留服务端差异及影响范围。
  private acceptPreview(result: FieldPreview) {
    this.previewData = result;
    this.previewSignature = signature(this.draft, this.mode);
    this.issue = result.mandatoryViolation || result.blocked ? 'blocked' : '';
  }

  // 生成预览与保存共用的变更字段，继承模式不提交矩阵。
  private payload(scope: FieldScope): FieldChange {
    const independent = this.mode === 'INDEPENDENT';
    return {
      scope: { ...scope, catalogOnly: undefined },
      data: independent ? this.draft : undefined,
      mode: this.mode,
      companyVersion: this.source?.companyVersion,
      storeVersion: this.source?.storeVersion,
      updateMask: independent ? 'data,mode' : 'mode',
    };
  }

  // 409 先读最新设置，其他失败只提供回查且不换请求号。
  private async saveFailed(error: unknown, scope: FieldScope, ticket: number) {
    const code = personnelFailure(error);
    this.saveMessage = personnelMessage(error);
    if (code !== 409) {
      this.issue = code === 'network' || code === 503 ? 'unknown' : 'rejected';
      return;
    }
    try {
      const latest = await this.api.ReadFieldMatrix(scope);
      if (ticket !== this.sequence) return;
      this.source = latest;
      this.previewData = undefined;
      this.previewSignature = '';
      this.requestKey = crypto.randomUUID();
      this.issue = 'conflict';
    } catch {
      // 已收到冲突，回读失败不改变本次保存被拒的事实。
      if (ticket === this.sequence) this.issue = 'conflict';
    }
  }

  // 预览只提交矩阵和模式，不写业务事实。
  async preview(scope: FieldScope) {
    if (this.busy || !this.source) return;
    const ticket = ++this.sequence;
    this.busy = true;
    this.issue = '';
    try {
      const result = await this.api.PreviewFieldMatrix(this.payload(scope));
      if (ticket === this.sequence) this.acceptPreview(result);
    } catch {
      if (ticket === this.sequence) this.issue = 'previewFailed';
    } finally {
      if (ticket === this.sequence) this.busy = false;
    }
  }

  // 成功读取后建立新草稿，失败时由页面保留失败提示。
  async read(scope: FieldScope) {
    const ticket = ++this.sequence;
    this.busy = true;
    this.issue = '';
    // 切换范围或读取失败都不能继续展示旧矩阵。
    this.source = undefined;
    this.draft = [];
    this.previewData = undefined;
    try {
      const result = await this.api.ReadFieldMatrix(scope);
      if (ticket === this.sequence) this.accept(result);
    } catch {
      if (ticket === this.sequence) this.issue = 'readFailed';
    } finally {
      if (ticket === this.sequence) this.busy = false;
    }
  }

  // 保存必须具有有效预览、非空原因且草稿未再变化。
  async save(scope: FieldScope) {
    if (this.busy || !this.canSave) return;
    const ticket = ++this.sequence;
    this.busy = true;
    try {
      // 只有正式保存携带请求号、原因和预览凭证。
      const change = {
        ...this.payload(scope),
        requestKey: this.requestKey,
        reason: this.reason.trim(),
        proof: this.proof,
      };
      const result = await this.api.SaveFieldMatrix(change);
      if (ticket === this.sequence) this.accept(result);
    } catch (error) {
      if (ticket === this.sequence) await this.saveFailed(error, scope, ticket);
    } finally {
      if (ticket === this.sequence) this.busy = false;
    }
  }

  // 服务端返回的张数直接展示，不由前端推算。
  get blockedCount() {
    return this.previewData?.blocked ?? 0;
  }

  // 可保存状态同时核对预览指纹、凭证和原因。
  get canSave() {
    const current = signature(this.draft, this.mode);
    return Boolean(
      this.proof &&
        this.reason.trim() &&
        this.previewSignature === current &&
        !this.previewData?.mandatoryViolation &&
        !this.blockedCount,
    );
  }

  // 预览凭证只来自最近一次服务端预览。
  private get proof() {
    return this.previewData?.proof ?? '';
  }
}
