// 指定 HR 负责人只维护服务端返回的成员集合，不新增前端权限判断。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { personnelFailure, personnelMessage } from '#/api';

// 负责人接口及后端展示类型。
type StewardApi = PersonnelGroups['fields'];
type StewardList = PersonnelResult<StewardApi['ReadStewards']>;
export type StewardCandidate = NonNullable<StewardList['candidates']>[number];
export type StewardCompany = NonNullable<StewardList['companies']>[number];
export type StewardRecord = NonNullable<StewardList['history']>[number];

// 后端候选只排除当前登录人，最终资格仍由保存接口核验。
export function stewardCandidates(
  rows: StewardCandidate[],
  actor: number,
): StewardCandidate[] {
  return rows.filter((row) => row.memberId && row.memberId !== actor);
}

// 一次指定会话保留整组选择、原版本、原因和请求号。
export class StewardSession {
  private readonly actor: number; // 当前登录成员，禁止指定自己
  private readonly api: StewardApi; // 真实负责人接口
  private sequence = 0; // 公司代次，丢弃迟到响应
  assignedIds: number[] = []; // 服务端最新负责人
  busy = false; // 防止重复提交
  candidates: StewardCandidate[] = []; // 合格候选人
  companies: StewardCompany[] = []; // 可指定负责人的公司
  current: StewardCandidate[] = []; // 现任负责人中文展示
  history: StewardRecord[] = []; // 只读指定与取消记录
  issue = ''; // 本地化错误提示
  memberIds: number[] = []; // 待确认整组选择
  needsBackup = false; // 是否需要补一位负责人
  reason = ''; // 指定或取消原因
  requestKey = ''; // 同一次操作请求号
  saveMessage = ''; // 只保留统一人事入口的本地化提示
  version = '0'; // 服务端乐观锁版本

  // 注入当前登录成员和真实接口。
  constructor(api: StewardApi, actor: number) {
    this.api = api;
    this.actor = actor;
  }

  // 成功回执替换服务端与本地整组状态。
  private accept(result: StewardList) {
    this.refreshReference(result);
    if (this.current.length === 0 && result.memberIds)
      this.assignedIds = [...result.memberIds];
    this.memberIds = [...this.assignedIds];
    this.reason = '';
    this.issue = '';
  }

  // 请求字段与接口契约逐项对应。
  private payload(companyKey: string) {
    return {
      companyKey,
      memberIds: [...this.memberIds],
      expectedVersion: this.version,
      reason: this.reason.trim(),
      requestKey: this.requestKey,
      updateMask: 'memberIds',
    };
  }

  // 重新读取版本与候选时保留用户准备提交的选择。
  private refreshReference(result: StewardList) {
    this.current = result.current ?? [];
    this.candidates = result.candidates ?? [];
    this.history = result.history ?? [];
    this.assignedIds = this.current
      .map((row) => row.memberId ?? 0)
      .filter(Boolean);
    this.version = result.version ?? '0';
    this.needsBackup = Boolean(result.needsBackup);
    this.requestKey = crypto.randomUUID();
  }

  // 冲突只更新最新参照，不覆盖本地待确认选择。
  private async saveFailed(error: unknown, companyKey: string, ticket: number) {
    const code = personnelFailure(error);
    this.saveMessage = personnelMessage(error);
    if (code !== 409) {
      this.issue = code === 'network' || code === 503 ? 'unknown' : 'rejected';
      return;
    }
    try {
      const result = await this.api.ReadStewards({ companyKey });
      if (ticket !== this.sequence) return;
      this.refreshReference(result);
      this.issue = 'conflict';
    } catch {
      // 已收到冲突，回读失败不改变本次保存被拒的事实。
      if (ticket === this.sequence) this.issue = 'conflict';
    }
  }

  // 每次打开都读取最新整组负责人。
  async read(companyKey: string) {
    const ticket = ++this.sequence;
    this.busy = true;
    this.issue = '';
    this.current = [];
    this.candidates = [];
    this.assignedIds = [];
    this.memberIds = [];
    try {
      const result = await this.api.ReadStewards({ companyKey });
      if (ticket === this.sequence) this.accept(result);
    } catch {
      if (ticket === this.sequence) this.issue = 'readFailed';
    } finally {
      if (ticket === this.sequence) this.busy = false;
    }
  }

  // 首次只读取可指定公司的目录。
  async readCatalog() {
    const ticket = ++this.sequence;
    this.busy = true;
    this.issue = '';
    try {
      const result = await this.api.ReadStewards({ catalogOnly: true });
      if (ticket !== this.sequence) return;
      this.companies = result.companies ?? [];
      this.candidates = result.candidates ?? [];
      this.history = result.history ?? [];
    } catch {
      if (ticket === this.sequence) this.issue = 'readFailed';
    } finally {
      if (ticket === this.sequence) this.busy = false;
    }
  }

  // 整组保存只提交成员掩码，失败保留选择和原因。
  async save(companyKey: string) {
    if (this.busy || this.validate()) return;
    const ticket = ++this.sequence;
    this.busy = true;
    this.issue = '';
    try {
      const result = await this.api.SetStewards(this.payload(companyKey));
      if (ticket === this.sequence) this.accept(result);
    } catch (error) {
      if (ticket !== this.sequence) return;
      await this.saveFailed(error, companyKey, ticket);
      return error;
    } finally {
      if (ticket === this.sequence) this.busy = false;
    }
  }

  // 首次指定与取消后都至少保留两名不同人员。
  validate() {
    return this.validateSelection() || (this.reason.trim() ? '' : 'reason');
  }

  // 原因弹窗打开前先核对整组选择。
  validateSelection() {
    if (new Set(this.memberIds).size !== this.memberIds.length)
      return 'duplicate';
    if (this.memberIds.includes(this.actor)) return 'self';
    return this.memberIds.length < 2 ? 'minimum' : '';
  }
}
