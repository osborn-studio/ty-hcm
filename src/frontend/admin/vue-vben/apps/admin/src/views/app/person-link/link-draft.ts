// 一份还没提交的对应申请。离开、换账套或失去权限后，员工、工号和原因全部清掉。
import type { Ticket } from '../access/review-session';

import type { UserEditor } from '#/api/composables/enterprise-users';
import type {
  LinkApplication,
  LinkPerson,
  LinkReason,
  LinkSource,
} from '#/api/composables/person-links';

import { enterpriseUsers } from '#/api/composables/enterprise-users';
import {
  findLinkPeople,
  linkReason,
  submitLink,
} from '#/api/composables/person-links';

import { GuardedSession, status } from '../access/review-session';
import { reasonText } from './form';

/** 每次找几个人。 */
export const PEOPLE_SIZE = 20;
// 失去资格的清屏。
const LOST = new Set<string>(['PERSON_LINK_FORBIDDEN', 'SESSION_INVALID']);
// 选的人已经不能用，要重新选。
const AGAIN = new Set<string>([
  'PERSON_LINK_PENDING',
  'PERSON_LINK_PERSON',
  'PERSON_LINK_TAKEN',
]);

// 没有写明原因，但能确定没有办成的状态码。
const SETTLED: Record<number, string> = {
  400: 'invalid',
  404: 'changed',
  409: 'changed',
  410: 'changed',
  422: 'invalid',
};

/** 提交页要用的账号内容。人员编号不带出来。 */
function describe(view: UserEditor) {
  const { account } = view;
  return {
    bound: !!account?.personKey, // 已经对应了员工
    grants: Number(account?.assignments ?? 0), // 现有的分工数
    name: account?.realname ?? '', // 显示名
    normal: account?.status === 'NORMAL', // 没有停用
    username: account?.username ?? '', // 登录名
    version: account?.version ?? '', // 身份版本
  };
}

/** 提交页的填写、查找和提交。 */
export class LinkDraft extends GuardedSession {
  private search = 0; // 先找的结果晚到时丢弃
  private sent?: LinkApplication; // 上次提交的内容，重试时编号不变
  private ticket?: Ticket; // 本次打开的代次
  account?: ReturnType<typeof describe>; // 要对应的账号
  found = 0; // 符合条件的人数
  missed = ''; // 没有找成的原因
  page = 1; // 候选的当前页
  people: LinkPerson[] = []; // 这一页候选
  picked?: LinkPerson; // 选中的员工
  problem = ''; // 缺少的内容
  query = ''; // 查找条件
  reason = ''; // 提交原因
  searching = false; // 正在查找
  source: LinkSource = 'ROSTER'; // 从哪里找
  state = ''; // 提交后的状态，有值表示已经收到结果
  step: 'check' | 'fill' = 'fill'; // 填写或核对
  unknown = false; // 提交后没有收到结果

  // 只在创建时指定账号，不随页面变化。
  constructor(private readonly userId: number) {
    super();
  }

  // 姓名、工号、原因和候选一起清掉。
  protected wipe() {
    this.search++;
    this.account = undefined;
    this.forget();
    this.unknown = false;
    this.problem = '';
    this.sent = undefined;
    this.state = '';
  }

  // 服务端写明了原因，没有存下这份申请。
  private explain(reason: LinkReason) {
    this.issue = `submit.${reason}`;
    // 前一次没有收到结果时，可能已经存下，不能因为这次没办成就放开修改。
    if (this.unknown && reason === 'PERSON_LINK_UNAVAILABLE') return;
    this.unknown = false;
    if (reason === 'PERSON_LINK_CONFLICT') this.sent = undefined;
    if (!AGAIN.has(reason)) return;
    this.picked = undefined;
    this.step = 'fill';
    void this.find(1);
  }

  // 已经交出去或不再需要的填写内容。
  private forget() {
    this.found = 0;
    this.missed = '';
    this.people = [];
    this.picked = undefined;
    this.query = '';
    this.reason = '';
    this.searching = false;
    this.step = 'fill';
  }

  // 先按显示名找一次，多数时候就是本人。
  private async look() {
    if (!this.account?.normal) return;
    this.query = this.account.name;
    await this.find();
  }

  // 没有找成。失去资格清屏，其余留着已填的内容。
  private miss(error: unknown) {
    const reason = linkReason(error);
    if (LOST.has(reason)) return this.clear(`submit.${reason}`);
    this.missed = reason ? `submit.${reason}` : 'unread';
  }

  // 读取账号。重新读取时不动已经填的内容。
  private async read(ticket: Ticket) {
    this.loading = true;
    // 只读这一个账号，不带出别的资料。
    try {
      const view = await enterpriseUsers.ReadEditor({ userId: this.userId });
      if (!this.accepts(ticket)) return false;
      this.account = describe(view);
      this.issue = '';
    } catch (error) {
      if (!this.accepts(ticket)) return false;
      const code = status(error);
      if (code === 401 || code === 403) this.clear('denied');
      else
        this.issue =
          code === 404 ? 'submit.PERSON_LINK_NOT_FOUND' : 'accountUnread';
    }
    this.loading = false;
    return !!this.account && !this.issue;
  }

  // 每个失败原因决定留下什么、回到哪一步。
  private refuse(error: unknown) {
    const reason = linkReason(error);
    const code = status(error);
    this.busy = false;
    if (LOST.has(reason) || (!reason && (code === 401 || code === 403)))
      return this.clear(reason ? `submit.${reason}` : 'denied');
    if (reason) return this.explain(reason);
    // 没有写明原因的失败：明确没办成的可以改，其余都当作没有收到结果。
    this.issue = SETTLED[code] ?? 'retry';
    this.unknown = this.issue === 'retry';
  }

  // 内容没变就沿用原来的编号，变了才换新的。没有收到结果时原样重发。
  private seal(): LinkApplication {
    if (this.unknown && this.sent) return this.sent;
    const fields = {
      accountVersion: this.account?.version ?? '',
      reason: reasonText(this.reason) ?? '',
      ref: this.picked?.ref ?? '',
      source: this.source,
      userId: this.userId,
    };
    const { requestKey = '', ...last } = this.sent ?? {};
    const same = JSON.stringify(last) === JSON.stringify(fields);
    return { ...fields, requestKey: same ? requestKey : crypto.randomUUID() };
  }

  /** 按现在的条件找员工。 */
  async find(page = 1) {
    const { ticket } = this;
    if (!ticket) return;
    const turn = ++this.search;
    Object.assign(this, {
      found: 0,
      missed: '',
      page,
      people: [],
      searching: true,
    });
    const { source } = this;
    const query = this.query.trim();
    // 条件只放正文，晚到的旧结果不显示。
    try {
      const input = { page, pageSize: PEOPLE_SIZE, query, source };
      const result = await findLinkPeople(input);
      if (!this.accepts(ticket) || turn !== this.search) return;
      this.people = result.items ?? [];
      this.found = Number(result.total ?? 0);
    } catch (error) {
      if (!this.accepts(ticket) || turn !== this.search) return;
      this.miss(error);
    }
    this.searching = false;
  }

  /** 换一个来源重新找，之前选的人作废。 */
  from(source: LinkSource) {
    this.source = source;
    this.picked = undefined;
    return this.find();
  }

  /** 缺员工或原因时说明，齐了才进入核对。 */
  next() {
    this.problem = '';
    this.issue = '';
    if (!this.picked) this.problem = 'personIssue';
    else if (!reasonText(this.reason)) this.problem = 'reasonIssue';
    if (!this.problem) this.step = 'check';
  }

  /** 选一名员工，不能选的不接受。 */
  pick(person: LinkPerson) {
    if (!person.selectable || !person.ref) return;
    this.picked = person;
    this.problem = '';
  }

  /** 账号有变化后重新读取，已选的员工和原因不动。 */
  async reread() {
    const { ticket } = this;
    if (!ticket) return;
    const fresh = !this.account;
    if ((await this.read(ticket)) && fresh) await this.look();
  }

  /** 读取账号，填好带过来的原因。 */
  async start(reason: string) {
    this.ticket = this.begin();
    if (!this.ticket) return;
    this.reason = reason;
    if (await this.read(this.ticket)) await this.look();
  }

  /** 提交一次。收到结果以前不再接受第二次。 */
  async submit() {
    const { ticket } = this;
    if (this.busy || !ticket || !this.picked || !this.accepts(ticket)) return;
    this.sent = this.seal();
    this.busy = true;
    this.issue = '';
    try {
      const receipt = await submitLink(this.sent);
      if (!this.accepts(ticket)) return;
      this.forget();
      this.unknown = false;
      this.state = receipt.state || 'OPEN';
      this.busy = false;
    } catch (error) {
      if (this.accepts(ticket)) this.refuse(error);
    }
  }

  // 已经选过人或写过原因，还没有交出去。
  get dirty() {
    return !this.state && (!!this.picked || !!this.reason.trim());
  }
}
