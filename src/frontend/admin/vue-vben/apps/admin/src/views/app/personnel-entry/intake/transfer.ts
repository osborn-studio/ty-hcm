// 模板选项、分块上传、重新核实与原批次查证。
import type { Issue, Line } from './selection';

import type { PersonnelGroups } from '#/api';

import { shallowReactive } from 'vue';

import { confirmBody } from './selection';
import { uploadSource } from './workbook';

type Entry = Pick<
  PersonnelGroups['entry'],
  | 'BeginIntake'
  | 'ConfirmIntake'
  | 'PartIntake'
  | 'PreviewIntake'
  | 'TemplateIntake'
>;
export interface Option {
  objectId: string; // 获权受理门店
  templateKey: string; // 双签模板
  kind: string; // 新员工或在职员工
  storeName?: string; // 门店显示名
  companyName?: string; // 公司显示名
}
export interface Batch {
  templateKey?: string; // 已核准的原模板
  requestId?: string; // 原上传请求
  objectId?: string; // 原受理门店
  firstAt?: string; // 首次上传时间
  deadline?: string; // 文件与检查结果的共同截止时间
}
export interface Preview extends Batch {
  state?: string; // 文件检查结果
  content?: string; // 脱敏清单
  snapshot?: string; // 当前检查版本
  issues?: Partial<Issue>[]; // 安全字典说明
  lines?: ({
    name?: string; // 授权姓名
    positionName?: string; // 岗位
    registration?: string; // 预发登记号
    start?: string; // 入职日期
    storeName?: string; // 门店
  } & Line)[];
}

// 只请求办理范围，不在查询时预发登记。
export async function intakeOptions(
  api: Pick<Entry, 'TemplateIntake'>,
  kind: string,
) {
  const query = { optionsOnly: true };
  const reply = (await api.TemplateIntake(query)) as {
    batches?: Batch[];
    options?: Option[];
  };
  const options = (reply.options ?? []).filter(
    (o) => o.kind === kind && o.objectId && o.templateKey,
  );
  return { options, batches: reply.batches ?? [] };
}

// 不使用本地日期推算期限。
export function expired(deadline?: string) {
  return !!deadline && !(Date.parse(deadline) > Date.now());
}

// 首次确认成功是已发出的待填写单，之后回查返回已受理。
function receiptState(line: Line) {
  if (line.state === 'FILL' && line.caseId) return 'ACCEPTED';
  return line.state;
}

// 一个实例只绑定一个文件和一次操作。
class Transfer {
  private readonly id: string; // 原办理请求
  private pending: string[] = []; // 待回查的组
  private sent = false; // 已传完后仅回查预检
  private source?: Awaited<ReturnType<typeof uploadSource>>; // 仅在传输中持有
  private verified: string[] = []; // 上次预检通过的核实记录
  readonly state = shallowReactive({
    deadline: undefined as string | undefined, // 截止时刻
    firstAt: undefined as string | undefined, // 首次上传
    result: undefined as Preview | undefined, // 当前预检
    unknown: false, // 只能回查
    confirmed: 0, // 此次已受理
  });

  // 续办沿用原请求。
  constructor(
    private api: Entry,
    private scope: Option,
    batch: Batch,
    private check: () => void,
  ) {
    this.id = batch.requestId || crypto.randomUUID();
    this.times(batch);
  }

  // 原文件受理后才登记首次上传时间。
  private async begin(header: { digest: string; size: string }) {
    const request = {
      ...this.request(),
      templateKey: this.scope.templateKey,
      ...header,
    };
    this.times(await this.api.BeginIntake(request));
  }

  // 缺少明确结果时保留查询入口，不因一时没有结果而重办。
  private receipt(reply: Preview) {
    const decisions = new Map(
      reply.lines?.map((line) => [line.key, receiptState(line)]),
    );
    const states = this.pending.map((key) => decisions.get(key));
    this.state.confirmed = states.filter(
      (state) => state === 'ACCEPTED',
    ).length;
    this.state.unknown = states.some(
      (state) => state !== 'ACCEPTED' && state !== 'FAILED',
    );
    // 明确失败的行保留原行号，要求更正后重传。
    if (this.state.unknown || !states.includes('FAILED')) return;
    const lines = this.state.result?.lines?.map((line) => ({
      ...line,
      state: decisions.get(line.key) ?? line.state,
    }));
    this.state.result = { lines };
  }

  // 每次网络操作之前核对会话。
  private request() {
    this.check();
    return { objectId: this.scope.objectId, requestId: this.id };
  }

  // 保留首次受理返回的时间。
  private times(reply: Batch) {
    this.state.deadline ??= reply.deadline;
    this.state.firstAt ??= reply.firstAt;
  }

  // 重新预检成功才更新已核名单。
  async preview(verified = this.verified) {
    const result: Preview = await this.api.PreviewIntake({
      ...this.request(),
      verifiedNewRegistrations: verified,
    });
    this.check();
    this.verified = verified;
    this.times(result);
    this.state.result = result;
    if (this.state.unknown) this.receipt(result);
  }

  // 确认丢失回执只做原批次预检。
  async submit() {
    if (this.state.unknown) return this.preview();
    if (expired(this.state.deadline))
      throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
    const query = {
      ...this.request(),
      verifiedNewRegistrations: this.verified,
    };
    const body = confirmBody(query, this.state.result ?? {});
    if (!body || this.state.confirmed) return;
    this.pending = body.keys;
    try {
      const reply = await this.api.ConfirmIntake(body);
      this.receipt(reply);
    } catch (error) {
      const code = (error as { code?: number })?.code;
      this.state.unknown = !code || code >= 500;
      throw error;
    }
  }

  // 把文件发给原受理门店，成功后立即释放。
  async upload(file: File) {
    if (this.sent) return this.preview();
    if (this.source?.file !== file) this.source = await uploadSource(file);
    const { header, send } = this.source;
    await send(
      () => this.begin(header),
      async (part) => {
        await this.api.PartIntake({ ...this.request(), ...part });
      },
    );
    this.sent = true;
    this.source = undefined;
    await this.preview();
  }

  // 仅在获准逐人核实为新人后提交登记号。
  async verify(registration: string) {
    if (registration && !this.state.unknown)
      await this.preview([...new Set(this.verified).add(registration)]);
  }
}

// 业务页面传入当前授权代次的校验函数。
export function createBatch(
  api: Entry,
  scope: Option,
  batch: Batch = {},
  check: () => void = () => undefined,
) {
  return new Transfer(api, scope, batch, check);
}
