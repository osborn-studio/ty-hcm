import type { draftBody } from './issue';
import type { Row } from './list';

// 图46、47只在当前办理保留草稿与回查闭包。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { sendOnce } from '../personnel-entry/session';
import { revisionTarget } from './issue';

type Exit = PersonnelGroups['exit'];
type Approval = PersonnelGroups['approval'];
type Receipt = PersonnelResult<Exit['IssuePersonnelExit']>;
type Body = ReturnType<typeof draftBody>;
export type Command = Parameters<Approval['ChangePersonnelApproval']>[0];
interface Methods {
  issue: Exit['IssuePersonnelExit']; // 初次保存
  save: Exit['SavePersonnelPageRevision']; // 修改当前修订
  preview: Approval['PreviewPersonnelApproval']; // 送审预览
  submit: Approval['ChangePersonnelApproval']; // 确认写入
}

// 版本或预览已失效，停止写入。
export function conflict(): never {
  throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
}

// 预览失败不是写入超时，允许再次核对。
export function approvalFlow(api: Pick<Methods, 'preview' | 'submit'>) {
  const write = sendOnce<Command, Receipt>(api.submit);
  let replay: (() => Promise<Receipt>) | undefined;
  // 只用本次预览给出的凭据。
  async function approve(input: Command) {
    replay = undefined;
    const { proof } = await api.preview(input);
    if (!proof) conflict();
    replay = () => write({ ...input, proof });
    return replay();
  }
  return {
    approve,
    lookup: () => replay?.() ?? conflict(),
    sent: () => !!replay,
  };
}

// 修订请求的请求号只放入离职正文。
function saveOnce(api: Methods) {
  type Change = { body: Body; target: ReturnType<typeof revisionTarget> };
  const issue = sendOnce<Body, Receipt>(api.issue);
  const change = sendOnce<Change, Receipt>(({ target, body, requestId }) =>
    api.save({ ...target, exit: { ...body, requestId } }),
  );
  return (body: Body, row?: Row) =>
    row ? change({ target: revisionTarget(row), body }) : issue(body);
}

// 建稿和送审是两个独立动作。先确认建稿成功才准备送审。
class DraftWorkflow {
  private pending?: () => Promise<Row>; // 原写入结果回查
  private readonly review; // 独立预览
  private row?: Row; // 当前修订
  private saved?: string; // 已保存内容
  private readonly write; // 原号保存

  // 每次打开独立持有，不跨单共享请求号。
  constructor(api: Methods, initial?: Row, baseline?: Body) {
    this.write = saveOnce(api);
    this.review = approvalFlow(api);
    this.row = initial;
    this.saved = JSON.stringify(baseline);
  }

  // 核实受理回执完整后再接受新版本。
  private async record(body: Body) {
    const reply = await this.write(body, this.row);
    revisionTarget(reply);
    this.row = {
      ...this.row,
      caseId: reply.caseId,
      revisionId: reply.revisionId,
      revisionNo: reply.revisionNo,
      version: reply.version,
    };
    this.saved = JSON.stringify(body);
    return this.row;
  }

  // 最新有效定位。
  current() {
    return this.row;
  }

  // 核对后仍须由经办人决定是否继续送审。
  async lookup() {
    if (!this.pending) return this.review.lookup();
    const row = await this.pending();
    this.pending = undefined;
    return row;
  }

  // 送审前不重复保存相同内容。
  async save(body: Body) {
    if (this.row && this.saved === JSON.stringify(body)) return this.row;
    this.pending = () => this.record(body);
    return this.lookup();
  }

  // 只在实际写入后才锁定回查。
  sent() {
    return !!this.pending || this.review.sent();
  }

  // 回执来自最新已保存稿，禁止用工作版本代替。
  async submit() {
    if (!this.row) conflict();
    const { caseId, revisionNo, expectedVersion } = revisionTarget(this.row);
    return this.review.approve({
      caseId,
      revisionNo,
      expectedVersion,
      action: 'SUBMIT',
    });
  }
}

// 同一页面可从重新核对过的版本恢复。
export function draftWorkflow(api: Methods, initial?: Row, baseline?: Body) {
  return new DraftWorkflow(api, initial, baseline);
}
