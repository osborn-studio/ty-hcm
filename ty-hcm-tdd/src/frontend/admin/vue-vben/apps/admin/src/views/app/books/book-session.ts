// 当前登录的账套与核准组合只取自生成的企业账套服务。
import type {
  BookApproval,
  BookList,
  BookOpening,
  BookOption,
  TokenReply,
} from '#/api/generated/hcm/hcm/service/v1';

import {
  available,
  bookState,
  ChoiceHistory,
  createBookFence,
} from '../../../store/book-selection';

interface BookGateway {
  list: () => Promise<BookList>; // 实时获权的选择范围
  select: (id: string) => Promise<TokenReply>; // 切换会话
  open: (request: BookOpening) => Promise<BookOption>; // 开立新账套
  adopt?: (session: TokenReply) => void; // 清理当前环境后进入工作台
}

export interface BookForm {
  code: string; // 用户录入的账套编码
  name: string; // 用户录入的账套名称
  approvalId: string; // 获批的组织、人员和时段的组合编号
}

// 仅接受可完整展示的核准组合，拒绝缺失首管和过期授权。
function validApproval(row: BookApproval) {
  const from = Date.parse(row.from ?? '');
  const until = Date.parse(row.until ?? '');
  // 展示和提交前均需核对完整首管资料。
  return Boolean(
    row.approvalId &&
      row.orgId &&
      row.orgName &&
      row.adminId &&
      row.adminName &&
      row.purpose &&
      row.business &&
      from < until &&
      until > Date.now(),
  );
}

// 编码采用后端允许的字符集，名称按 Unicode 码点计数。
function validFields({ code, name }: BookForm) {
  if (!/^[a-zA-Z0-9][\w-]{0,63}$/u.test(code)) return false;
  const size = [...name.trim()].length;
  return size > 0 && size <= 120 && !/\p{Cc}/u.test(name);
}

// 保存确认时的核准快照，服务端仍会根据编号核对原值。
function opening(form: BookForm, approval: BookApproval): BookOpening {
  const { approvalId, orgId, adminId, from, until } = approval;
  return {
    approvalId,
    orgId,
    adminId,
    from,
    until,
    code: form.code,
    name: form.name.trim(),
    requestKey: crypto.randomUUID(),
  };
}

// 每次进入或离开页面都废弃旧请求，禁止切换后回填原有范围。
export class BookSession {
  private readonly api: BookGateway; // 唯一服务入口
  private readonly enabled: () => boolean; // 实时入口权限
  private readonly fence = createBookFence(); // 单个视图实例独有
  private reselect = false; // 选择已撤销或需再次核对
  private selected = ''; // 当前会话的选择
  private writing = false; // 聚焦只能替代读取，不能打断确认写入
  busy = false; // 处理中禁止二次提交
  created?: BookOption; // 本次开账回执
  expired = false; // 上次选择已被后端撤回
  issue = ''; // 本地化错误键
  items: BookOption[] = []; // 当前有效候选
  openings: BookApproval[] = []; // 当前可用于开账的核准组合
  review?: BookOpening; // 一次待确认的原始开账请求

  // 由页面注入生成的 API 和当前会话能力。
  constructor(
    api: BookGateway,
    enabled: () => boolean,
    private readonly history = new ChoiceHistory(),
  ) {
    this.api = api;
    this.enabled = enabled;
  }

  // 只有候选和原选择一致时才允许显示当前可用内容。
  private acceptList(
    list: BookList,
    items: BookOption[],
    selected: string,
    manual: boolean,
  ) {
    this.items = items;
    this.selected = selected;
    this.expired = Boolean(list.mustReselect);
    this.reselect = manual || Boolean(this.created && !selected);
    if (selected) this.openings = list.openings?.filter(validApproval) ?? [];
    this.busy = false;
  }

  // 切换时或退出后保留的新请求才可接纳响应。
  private accepts(ticket: number) {
    return this.enabled() && this.fence.current(ticket);
  }

  // 仅第一次未选、只有一个候选且后端不要求重选时自动提交。
  private async listed(list: BookList, force: boolean) {
    const items = available(list.items);
    const selected = list.selectedId ?? '';
    const decision = this.history.decide(
      items.map((row) => row.id ?? ''),
      selected,
      Boolean(list.mustReselect),
      force,
    );
    if (decision === 'conflict') {
      // 候选与原选择矛盾不代表服务已撤回，不标记失效，由页面保持受限。
      this.issue = 'conflict';
      return;
    }
    this.acceptList(list, items, selected, decision === 'manual');
    if (!this.selected && this.state.mode === 'ready')
      await this.select(this.state.bookId);
  }

  // 目标失效时重新获取范围，网络异常时保留原候选并提示重试。
  private async rejected(error: unknown) {
    const code = Number((error as { code?: number } | null)?.code);
    if ([403, 404, 409].includes(code)) {
      await this.load(true);
      return;
    }
    this.issue = 'selectFailure';
  }

  // 取消核对只放弃当前开账草稿，不影响账套选择。
  cancel() {
    if (this.busy) return;
    this.review = undefined;
    this.issue = '';
  }

  // 二次确认后仅提交原核准字段，不接受页面传入新的管理员和组织。
  async confirm() {
    if (this.busy || !this.review || !this.enabled()) return;
    const approval = this.openings.find(
      (item) => item.approvalId === this.review?.approvalId,
    );
    if (!approval || !validApproval(approval)) return this.load(true);
    const ticket = this.fence.capture();
    this.busy = true;
    this.writing = true;
    try {
      // 只接纳当前确认指令的回执。
      const result = await this.api.open(this.review);
      if (!this.accepts(ticket)) return;
      await this.load(false, result);
    } catch {
      if (this.accepts(ticket)) this.issue = 'openFailure';
    } finally {
      if (this.accepts(ticket)) {
        this.writing = false;
        this.busy = false;
      }
    }
  }

  // 隔离版本以外不访问账套服务。
  async load(force = false, created?: BookOption) {
    this.reset();
    if (!this.enabled()) return;
    this.created = created;
    this.busy = true;
    const ticket = this.fence.capture();
    try {
      // 只允许更新当前候选。
      const reply = await this.api.list();
      if (this.accepts(ticket)) await this.listed(reply, force);
    } catch {
      if (this.accepts(ticket)) {
        this.issue = 'loadFailure';
        this.history.interrupt();
      }
    } finally {
      if (this.accepts(ticket)) this.busy = false;
    }
  }

  // 用户只能选用这一轮已核准的组合；确认前不发送请求。
  prepare(form: BookForm) {
    if (this.busy || this.review || !this.enabled() || !validFields(form))
      return false;
    const approval = this.openings.find(
      (item) => item.approvalId === form.approvalId,
    );
    if (!approval || !validApproval(approval)) return false;
    this.review = opening(form, approval);
    this.issue = '';
    return true;
  }

  // 旧的候选读取由 load 的票据作废，提交和开账确认期间不重查。
  refreshPending() {
    if (!this.writing && !this.review && !this.selected) return this.load();
  }

  // 页面离开和主动刷新时不缓存候选、审批资料或待确认请求。
  reset() {
    this.fence.invalidate();
    this.writing = false;
    this.selected = '';
    this.items = [];
    this.openings = [];
    this.busy = false;
    this.reselect = false;
    this.expired = false;
    this.review = undefined;
    this.created = undefined;
    this.issue = '';
  }

  // 选择必须是后端返回的有效候选，成功后交给会话层整体重入。
  async select(id: string) {
    if (
      this.busy ||
      this.review ||
      !this.enabled() ||
      !this.items.some((row) => row.id === id)
    )
      return;
    const ticket = this.fence.capture();
    this.busy = true;
    this.writing = true;
    // 切换回执不能用于已离开的页面。
    try {
      const reply = await this.api.select(id);
      if (this.accepts(ticket)) this.api.adopt?.(reply);
    } catch (error) {
      if (this.accepts(ticket)) await this.rejected(error);
    } finally {
      if (this.accepts(ticket)) {
        this.writing = false;
        this.busy = false;
      }
    }
  }

  // 候选数量、原选中和撤权状态统一归约。
  get state() {
    return bookState(
      this.items.map((row) => row.id ?? ''),
      this.selected,
      this.reselect,
    );
  }
}
