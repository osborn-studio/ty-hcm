// 启用和补缺项共用原表，按后端核验的人组逐一受理。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { shallowReactive } from 'vue';

type Roster = PersonnelGroups['roster'];
type Api = Pick<Roster, 'PreviewOpening' | 'SubmitOpening'>;
type Preview = PersonnelResult<Api['PreviewOpening']>;
type Scope = { objectId: string; templateKey: string }; // 本店核准模板
type Request = Parameters<Api['SubmitOpening']>[0];
export type Task = Partial<
  NonNullable<PersonnelResult<Roster['ListOpening']>['items']>[number]
>;
export type Person = Partial<
  NonNullable<PersonnelResult<Roster['DetailOpening']>['items']>[number]
>;

// 受理定位缺失时回到检查，不按物理行猜测人组。
function changed(): never {
  throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
}

// 预检逐人计数，只有获准首行可以定位整个人。
function validated(result: Preview) {
  const { state, snapshot, eligible = 0, invalid = 0, total = 0 } = result;
  const rows = result.eligibleRows ?? [];
  if (state === 'INVALID' && !eligible && rows.length === 0) return [];
  if (
    state !== 'ELIGIBLE' ||
    !snapshot ||
    !eligible ||
    eligible + invalid !== total
  )
    changed();
  if (rows.length !== eligible || new Set(rows).size !== eligible) changed();
  if (rows.some((row) => !Number.isInteger(row) || row < 2 || row > 10_001))
    changed();
  return rows;
}

// 只允许处理当前预检原文，不能注入更新掩码或已填项。
class Batch {
  private readonly body: Request; // 请求号和正文在预检、提交和回查期间不变
  private pending?: Promise<void>; // 合并并发提交
  private rows: number[] = []; // 合格的首行
  readonly state = shallowReactive({
    count: 0, // 本次整组首行总数
    sent: 0, // 已取得真实受理回执
    unknown: false, // 原样回查
    conflict: false, // 重新预检
    result: undefined as Preview | undefined, // 当次人数和问题
  });

  // 仅在经办页内存持有，过滤模板选项中的展示名称。
  constructor(
    private api: Api,
    scope: Scope,
    content: string,
    private check: () => void,
  ) {
    this.body = {
      objectId: scope.objectId,
      templateKey: scope.templateKey,
      content,
      requestId: crypto.randomUUID(),
    };
  }

  // 未知结果按接口规定用原号原行原内容回查，查清后再由用户继续。
  private async process() {
    const { result, conflict, unknown } = this.state;
    if (!result?.snapshot || conflict) return;
    while (this.state.sent < this.rows.length) {
      this.check();
      const firstRow = this.rows[this.state.sent];
      await this.receive({ ...this.body, snapshot: result.snapshot, firstRow });
      if (unknown) break;
    }
    if (this.state.sent === this.rows.length) this.body.content = undefined;
  }

  // 核对未完成前只统计送达，不认为已进花名册。
  private async receive(input: Request) {
    try {
      const receipt = await this.api.SubmitOpening(input);
      this.check();
      if (receipt.state !== 'PENDING' || !receipt.snapshot || !receipt.groupId)
        throw Object.assign(new Error('PER_RECEIPT'), { code: 503 });
      this.state.sent++;
      this.state.unknown = false;
    } catch (error) {
      const code = (error as { code?: number })?.code;
      this.state.conflict = code === 409;
      this.state.unknown = !code || code >= 500;
      throw error;
    }
  }

  // 预检不会写入名册；已受理的首行不会再次加入本次队列。
  async preview() {
    if (this.pending || this.state.unknown) return;
    this.check();
    const result = await this.api.PreviewOpening({ ...this.body });
    this.check();
    const rows = validated(result);
    const sent = this.rows.slice(0, this.state.sent);
    const done = new Set(sent);
    this.rows = [...sent, ...rows.filter((row) => !done.has(row))];
    this.state.count = this.rows.length;
    this.state.result = result;
    this.state.conflict = false;
  }

  // 重复点击只共用一个在途操作。
  submit() {
    return (this.pending ??= this.process().finally(() => {
      this.pending = undefined;
    }));
  }

  // 每次重查后只列目前还能提交的人数。
  get remaining() {
    return this.state.count - this.state.sent;
  }
}

// 换文件或退回重交必须换请求号。
export function openingBatch(
  api: Api,
  scope: Scope,
  content: string,
  check: () => void = () => undefined,
) {
  return new Batch(api, scope, content, check);
}

// 经办人只查退回名单，列表与详情各自翻页，版本按原文传递。
export function returnedQuery(
  objectId: string,
  paging: { page: number; size: number },
  version?: string,
  batchKey?: string,
) {
  if (!objectId || (paging.page > 1 && !version)) changed();
  return {
    objectId,
    ...paging,
    returned: true,
    ...(paging.page > 1 ? { version } : {}),
    ...(batchKey ? { batchKey } : {}),
  };
}

// 退回后只定位公司和工号，不渲染卡证、工资和原件。
export function returnedRows(person: Person) {
  return (person.rows ?? []).map(({ fields }) => ({
    companyName: fields?.companyName,
    staffNo: fields?.staffNo,
  }));
}
