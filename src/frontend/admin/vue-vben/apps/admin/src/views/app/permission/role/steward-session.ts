// 指定 HR 负责人只维护服务端返回的成员集合，不新增前端权限判断。
import type { PersonnelGroups, PersonnelResult } from '#/api';

// 负责人接口与通用目录候选的最小展示结构。
type StewardApi = PersonnelGroups['fields'];
type StewardList = PersonnelResult<StewardApi['ReadStewards']>;
export interface StewardCandidate {
  id?: number; // 成员账号
  realname?: string; // 姓名
  status?: string; // 目录状态
  username?: string; // 同名辅助识别
}

// 仅有效且非本人的目录账号进入候选，最终资格仍由保存接口核验。
export function stewardCandidates(
  rows: StewardCandidate[],
  actor: number,
): StewardCandidate[] {
  return rows.filter(
    (row) => row.id && row.id !== actor && row.status === 'NORMAL',
  );
}

// 一次指定会话保留整组选择、原版本、原因和请求号。
export class StewardSession {
  private readonly actor: number; // 当前登录成员，禁止指定自己
  private readonly api: StewardApi; // 真实负责人接口
  assignedIds: number[] = []; // 服务端最新负责人
  busy = false; // 防止重复提交
  issue = ''; // 本地化错误提示
  memberIds: number[] = []; // 待确认整组选择
  needsBackup = false; // 是否需要补一位负责人
  reason = ''; // 指定或取消原因
  requestKey = ''; // 同一次操作请求号
  version = '0'; // 服务端乐观锁版本

  // 注入当前登录成员和真实接口。
  constructor(api: StewardApi, actor: number) {
    this.api = api;
    this.actor = actor;
  }

  // 成功回执替换服务端与本地整组状态。
  private accept(result: StewardList) {
    this.assignedIds = [...(result.memberIds ?? [])];
    this.memberIds = [...this.assignedIds];
    this.version = result.version ?? '0';
    this.needsBackup = Boolean(result.needsBackup);
    this.requestKey = crypto.randomUUID();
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

  // 冲突只更新最新参照，不覆盖本地待确认选择。
  private async saveFailed(error: unknown, companyKey: string) {
    if ((error as { code?: number })?.code !== 409) {
      this.issue = 'unknown';
      return;
    }
    try {
      const result = await this.api.ReadStewards({ companyKey });
      this.assignedIds = [...(result.memberIds ?? [])];
      this.version = result.version ?? '0';
      this.needsBackup = Boolean(result.needsBackup);
      this.requestKey = crypto.randomUUID();
      this.issue = 'conflict';
    } catch {
      this.issue = 'unknown';
    }
  }

  // 每次打开都读取最新整组负责人。
  async read(companyKey: string) {
    this.busy = true;
    this.issue = '';
    try {
      this.accept(await this.api.ReadStewards({ companyKey }));
    } catch {
      this.issue = 'readFailed';
    } finally {
      this.busy = false;
    }
  }

  // 整组保存只提交成员掩码，失败保留选择和原因。
  async save(companyKey: string) {
    if (this.busy || this.validate()) return;
    this.busy = true;
    this.issue = '';
    try {
      const result = await this.api.SetStewards(this.payload(companyKey));
      this.accept(result);
    } catch (error) {
      await this.saveFailed(error, companyKey);
    } finally {
      this.busy = false;
    }
  }

  // 首次指定与取消后都至少保留两名不同人员。
  validate() {
    if (new Set(this.memberIds).size !== this.memberIds.length)
      return 'duplicate';
    if (this.memberIds.includes(this.actor)) return 'self';
    if (this.memberIds.length < 2) return 'minimum';
    return this.reason.trim() ? '' : 'reason';
  }
}
