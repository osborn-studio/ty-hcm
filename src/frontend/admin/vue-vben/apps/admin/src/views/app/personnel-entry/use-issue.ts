// 图 11、12 表单控制器，所有业务内容仅在抽屉内存活。
import type { Detail, Draft, Field, PayGroup, Post, Values } from './issue';
import type { Directory } from './issue-schema';
import type { EntryRow } from './list';
import type { Former } from './rehire/binding';

import { computed, reactive, toRefs } from 'vue';

import { notification } from 'ant-design-vue';

import {
  personnelFailure,
  personnelMessage,
  personnelPaging,
  usePersonnel,
} from '#/api';

import { arrangementValues, jobKeys } from './actions';
import { t } from './intake/labels';
import {
  checkTerms,
  issueContent,
  issueFailure,
  loginHint,
  salaryValid,
} from './issue';
import { label } from './presentation';
import {
  accountAction,
  sourceBinding,
  verifiedBinding,
} from './rehire/binding';
import { directoryChoices, managerChoices, scopeFields } from './scopes';
import { resolveDraft, resumeDraft, sendOnce, updateTerms } from './session';

interface Input {
  former?: Former; // 已离职档案只带获权姓名
  row: EntryRow; // 原单
  edit: boolean; // 编辑安排
  directory: Directory; // 授权候选
}
interface Snapshot {
  values: Values; // 获权正文
  draft?: Draft; // 草稿原定位
  detail?: Detail; // 已发单办理版本
}
type Notice = { caseId?: string; message: string; refresh?: boolean };

// 编辑器持有独立的命令和最新快照。
class Editor {
  readonly api = usePersonnel(); // 本页请求
  readonly arrange = sendOnce(this.api.entry.ChangeEntryArrangement); // 修改
  baseline: Snapshot = { values: {} }; // 最后成功读取
  busy = false; // 在途
  checking = false; // 核对原回执
  conflict: Snapshot | undefined = undefined; // 冲突时的最新内容
  readonly create = sendOnce(this.api.entry.CreateEntryPageDraft); // 新建
  draftOnly = false; // 待核对的操作
  errors: Field[] = []; // 错误定位
  groups: PayGroup[] = []; // 工资组
  readonly issue = sendOnce(this.api.entry.IssuePersonnelEntry); // 发起
  login = ''; // 账号核对结果
  notice: Notice | undefined = undefined; // 安全提示
  postFields: string[] | undefined = undefined; // 选岗时重新核准的范围
  posts: Post[] = []; // 有效岗位
  registration = ''; // 只使用本次核对取得的归属
  scopes: Directory = {}; // 按入职日读取的可选公司和门店
  selectedAccount = false; // 经办人明确选用该账号
  sequence = 0; // 选岗请求代次
  state: 'failed' | 'loading' | 'ready' = 'loading'; // 页面加载
  readonly update = sendOnce(this.api.entry.SaveEntryPageDraft); // 保存
  values: Values = {}; // 当前输入

  constructor(
    readonly input: Input,
    readonly done: (id?: string) => void,
  ) {}

  // 两次核对的本人归属必须一致，停用与证据不足均不得复用。
  acceptLogin(state?: string, registration = '') {
    this.login = loginHint(state);
    if (this.login === 'existing' && !registration) this.login = 'taken';
    if (this.login !== 'existing' || this.registration !== registration)
      this.selectedAccount = false;
    this.registration = this.login === 'existing' ? registration : '';
    return this.login === 'activate' || this.selectedAccount;
  }
  // 普通编辑不改动服务器快照。
  change(changes: Values) {
    if (this.busy || this.checking || this.conflict) return;
    const old = this.values;
    this.values = updateTerms(old, changes, this.input.edit || !!this.target);
    this.errors = [];
    if (!this.notice?.refresh) this.notice = undefined;
    if (['login', 'name', 'store', 'company'].some((key) => key in changes))
      this.resetAccount();
    if (
      ['store', 'company', 'start', 'employment'].some((key) => key in changes)
    )
      void this.loadPosts();
    else if ('position' in changes) this.suggest();
  }
  // 无本人归属依据的账号不能因为姓名相同就复用。
  async checkLogin() {
    const { login, store, company, name } = this.values;
    if (!login?.trim() || !store || !company || !name?.trim()) {
      this.login = 'checkFirst';
      return false;
    }
    this.busy = true;
    try {
      return await this.lookup(login.trim(), store, company, name.trim());
    } catch (error) {
      this.notice = { message: personnelMessage(error, 'failed') };
      return false;
    } finally {
      this.busy = false;
    }
  }
  // 修改安排只按当前完整目标提交，不允许跨公司。
  async commitTerms(terms: ReturnType<typeof issueContent>['terms']) {
    const target = this.baseline.detail?.target;
    if (!target || terms?.company !== this.baseline.values.company)
      throw Object.assign(new Error('PER_CONFLICT'), {
        code: 409,
        reason: 'PER_ENTRY_COMPANY_CHANGE',
      });
    await this.arrange({ target, terms });
    notification.success({ message: label('changed') });
    this.done();
  }

  // 授权变化时不向对照表暴露原先可见、现已不可读的字段。
  compare() {
    const latest = this.conflict?.values;
    if (!latest) return [];
    return this.allowed.flatMap((raw) => {
      const key = raw as Field;
      if (latest[key] === this.values[key]) return [];
      return [
        {
          label: label(key === 'position' ? 'post' : key),
          before: this.display(key, latest[key]),
          after: this.display(key, this.values[key]),
        },
      ];
    });
  }

  // 已有草稿发单沿用原登记。
  async complete() {
    const content = this.content();
    if (this.input.edit) return this.commitTerms(content.terms);
    const selected = verifiedBinding(
      this.login === 'existing' ? 'EXISTING' : '',
      this.registration,
      this.selectedAccount,
    );
    const registration = this.baseline.draft?.registration ?? selected;
    const result = await this.issue({
      ...content,
      registration,
      draft: this.target,
      confirmed: true,
    });
    notification.success({ message: label('sent') });
    this.done(content.mode === 'PROXY' ? result.caseId : undefined);
  }

  // 保存整稿只接受获权字段。
  content() {
    const keys = this.allowed;
    const fields = Object.entries(this.values).filter(([key]) =>
      keys.includes(key),
    );
    return issueContent(
      Object.fromEntries(fields),
      this.binding.rehireEmploymentNo,
    );
  }

  // 对照只展示名称和业务值。
  display(key: Field, value: Values[Field]) {
    const { companies, stores } = { ...this.input.directory, ...this.scopes };
    const managers = managerChoices(this.post?.managers);
    if (value === undefined) return '';
    const names = { company: companies, store: stores, supervisor: managers };
    if (key === 'company' || key === 'store' || key === 'supervisor')
      return names[key]?.find((item) => item.value === value)?.label;
    if (key === 'position')
      return this.posts.find((item) => item.position === value)?.positionName;
    if (key === 'payGroup')
      return this.groups.find((item) => item.group === value)?.name;
    if (key === 'noProbation' || key === 'seat')
      return label(value === true || value === 'COUNT' ? 'yes' : 'no');
    if (key === 'mode') return label(value === 'PROXY' ? 'proxy' : 'selfMode');
    if (key === 'proxyKind' || key === 'employment')
      return label(String(value));
    return String(value);
  }

  // 只处理映射过的冲突类型，不展示服务端原文。
  async failed(error: unknown) {
    const code = personnelFailure(error);
    this.checking = code === 'network' || code === 503;
    if (code !== 409) {
      this.notice = { message: personnelMessage(error) };
      return;
    }
    const { hint, caseId } = issueFailure(error);
    this.notice = { message: label(hint), caseId };
    if (hint === 'taken') this.login = hint;
    if (hint === 'conflict' && (this.target || this.input.edit))
      await this.refresh();
  }

  // 有效岗位逐页拼接，最多每页一百条，切店后不再翻页。
  async fetchPosts(
    id: number,
    query: { company: string; day: string; employment?: string; store: string },
  ) {
    let page = 1;
    const all: Post[] = [];
    while (id === this.sequence) {
      const paging = personnelPaging({ page, pageSize: 100 });
      const result = await this.api.entry.ListEntryPosts({
        ...query,
        ...paging,
      });
      if (id !== this.sequence) return;
      all.push(...(result.items ?? []));
      if (!result.items?.length || all.length >= (result.total ?? 0)) {
        this.posts = all;
        this.groups = result.groups ?? [];
        this.postFields = result.editable ?? [];
        return;
      }
      page++;
    }
  }

  // 账号与代录说明只在新发起时填写。
  identityErrors() {
    const required: Field[] = ['mode', 'name', 'login'];
    if (this.values.mode === 'PROXY') {
      required.push('proxyKind');
      if (this.values.proxyKind === 'OTHER') required.push('proxyDetail');
    }
    return required.filter((field) => !String(this.values[field] ?? '').trim());
  }

  // 入职日调整只查询本日获批的门店，不用客户端日期推算。
  async loadDirectory(id: number, day: string) {
    try {
      const reply = await this.api.entry.ListEntryPosts({
        day,
        scopesOnly: true,
      });
      if (id === this.sequence) this.scopes = directoryChoices(reply.scopes);
    } catch (error) {
      if (id === this.sequence)
        this.notice = { message: personnelMessage(error, 'failed') };
    }
  }

  // 当前选择每变化一次，失效上次授权结果。
  async loadPosts() {
    const id = ++this.sequence;
    this.posts = [];
    this.groups = [];
    this.postFields = undefined;
    const { company, store, start: day, employment } = this.values;
    if (!day) {
      this.scopes = {};
      return;
    }
    if (!company || !store) {
      await this.loadDirectory(id, day);
      return;
    }
    try {
      await this.fetchPosts(id, { company, store, day, employment });
      if (id === this.sequence) this.suggest();
    } catch (error) {
      if (id === this.sequence)
        this.notice = { message: personnelMessage(error, 'failed') };
    }
  }

  // 草稿沿用本稿登记。新建单只能使用本次核对得到的登记。
  async lookup(login: string, store: string, company: string, name: string) {
    const registration = this.baseline.draft?.registration;
    const request = {
      login,
      store,
      company,
      name,
      ...this.binding,
      ...(!this.binding.rehireEmploymentNo && registration
        ? { registration }
        : {}),
    };
    const result = await this.api.entry.CheckEntryLogin(request);
    if (!this.binding.rehireEmploymentNo)
      return this.acceptLogin(
        result.state,
        registration ?? result.registration,
      );
    return this.rehireAccount(result);
  }

  // 正式发起和修改均按审批前条件核验。
  async prepare() {
    const group = this.groups.find(
      (item) => item.group === this.values.payGroup,
    );
    const keys = checkTerms(this.values, this.post, group);
    const last = this.input.former?.history.lastDay;
    if (last && this.values.start && this.values.start <= last)
      keys.push('start');
    if (!this.input.edit) keys.push(...this.identityErrors());
    this.errors = keys.filter((key) => this.allowed.includes(key));
    // 未获权项不提示名称，避免必填项无法操作又没有下一步。
    if (keys.length > 0 && this.errors.length === 0)
      this.notice = { message: label('editDenied') };
    if (keys.length > 0 || this.busy || this.checking || this.conflict)
      return false;
    return this.input.edit || this.checkLogin();
  }

  // 首次打开前不显示上一张单内容。
  async read() {
    this.state = 'loading';
    try {
      this.baseline = await this.snapshot();
      this.values = { ...this.baseline.values };
      await this.loadPosts();
      this.state = 'ready';
    } catch {
      this.state = 'failed';
    }
  }

  // 读最新失败时仍不能放开旧版本提交。
  async refresh() {
    this.notice = { message: label('conflict'), refresh: true };
    try {
      this.conflict = await this.snapshot();
      this.notice = undefined;
    } catch (error) {
      this.notice = {
        message: personnelMessage(error, 'failed'),
        refresh: true,
      };
    }
  }

  // 对照原账号办理方式。
  rehireAccount(result: Parameters<typeof accountAction>[0]) {
    // 返聘只接受本人原工作核实后的账号处置，不创建多余登记号。
    const action = accountAction(result);
    this.login = action ?? 'taken';
    // 返聘预查给出可入职的第一天，原档未展示离职日时也可核对。
    const { eligibleFrom } = result;
    const { start } = this.values;
    if (action && eligibleFrom && start && start < eligibleFrom) {
      this.notice = { message: t('eligibleFrom', { day: eligibleFrom }) };
      return false;
    }
    this.notice = action ? undefined : { message: t('recheck') };
    return !!action;
  }

  // 变更本人信息或重新读取冲突稿后取消上次选择。
  resetAccount() {
    this.login = '';
    this.registration = '';
    this.selectedAccount = false;
  }

  // 只有用户选择之后才推进到最新版本，仍需再次确认提交。
  resolve(keep: boolean) {
    if (!this.conflict) return;
    const latest = this.conflict;
    this.values = keep
      ? resolveDraft(this.baseline.values, this.values, latest.values)
      : { ...latest.values };
    this.baseline = latest;
    this.conflict = undefined;
    this.resetAccount();
    void this.loadPosts();
  }

  // 本次失败的填写保留，核对时锁住原动作。
  async save(draftOnly: boolean, replay = false) {
    if (this.checking !== replay || (replay && this.draftOnly !== draftOnly))
      return;
    if (this.busy || this.conflict || this.notice?.refresh) return;
    if (draftOnly && !this.validDraft()) return;
    this.draftOnly = draftOnly;
    this.busy = true;
    this.notice = undefined;
    try {
      await (draftOnly ? this.saveDraft() : this.complete());
      this.checking = false;
    } catch (error) {
      await this.failed(error);
    } finally {
      this.busy = false;
    }
  }

  // 已有草稿直接保存，不生成新单。
  async saveDraft() {
    const content = this.content();
    const draft = this.target
      ? await this.update({ target: this.target, content })
      : await this.create({ content });
    this.postFields = undefined;
    this.baseline = { draft, values: resumeDraft(draft) };
    this.values = { ...this.baseline.values };
    notification.success({ message: label('saved') });
  }

  // 必须由经办人亲自选用已核实的原账号。
  selectAccount(checked: boolean) {
    this.selectedAccount =
      checked && !!this.registration && this.login === 'existing';
  }

  // 新单、草稿和已发起单分别读回。
  async snapshot(): Promise<Snapshot> {
    if (this.input.edit) {
      const detail = await this.api.verify.ReadEntryVerification({
        caseId: this.input.row.caseId,
        purpose: 'EDIT_JOB',
      });
      return { detail, values: arrangementValues(detail.arrangement ?? {}) };
    }
    if (this.target) {
      const draft = await this.api.entry.ReadEntryPageDraft({
        target: this.target,
      });
      return { draft, values: resumeDraft(draft) };
    }
    const name = this.input.former?.profile.name;
    return {
      values: { mode: 'SELF', seat: 'COUNT', ...(name ? { name } : {}) },
    };
  }

  // 仅唯一建议允许自动带入。
  suggest() {
    if (
      !this.values.supervisor &&
      this.post?.supervisor &&
      !this.post.chooseSupervisor
    )
      this.values = { ...this.values, supervisor: this.post.supervisor };
  }

  // 草稿允许其他缺项，工资一旦填写则不能悄悄舍入。
  validDraft() {
    if (!this.values.company || !this.values.store) {
      this.notice = { message: label('draftScope') };
      return false;
    }
    if (
      this.allowed.includes('amount') &&
      this.values.amount &&
      !salaryValid(this.values.amount)
    ) {
      this.errors = ['amount'];
      return false;
    }
    return true;
  }

  // 已发单据使用 EDIT_JOB 专用授权投影。
  get allowed() {
    if (this.input.edit) return jobKeys(this.baseline.values);
    if (this.conflict?.draft) return this.conflict.draft.editable ?? [];
    if (this.postFields) return this.postFields;
    if (this.baseline.draft) return this.baseline.draft.editable ?? [];
    const stores = this.scopes.stores ?? this.input.directory.stores;
    return stores
      ? scopeFields(stores, this.values)
      : (this.input.directory.allowed ?? []);
  }

  // 保持发起、草稿和正式发单使用相同的工作定位。
  get binding() {
    return sourceBinding(
      this.input.former?.employmentNo,
      this.baseline.draft?.content,
    );
  }

  get dirty() {
    return JSON.stringify(this.values) !== JSON.stringify(this.baseline.values);
  }

  // 选岗后只读取本次选择对应的资料。
  get post() {
    return this.posts.find((item) => item.position === this.values.position);
  }

  get target() {
    return this.baseline.draft?.target ?? this.input.row.draftTarget;
  }
}

// 特殊错误提供具体的下一步。
function problem(key: Field) {
  const messages: Partial<Record<Field, string>> = {
    seat: 'badSeat',
    amount: 'badAmount',
    payGroup: 'badGroup',
    probationEnd: 'badTrial',
    supervisor: 'badSupervisor',
    exemptReason: 'badReason',
    position: 'badPost',
  };
  const message = messages[key];
  return message ? label(message) : label('required', { field: label(key) });
}

// 所有回调都绑定本次抽屉，避免模板事件丢失上下文。
export function useIssue(input: Input, done: (id?: string) => void) {
  const editor = reactive(new Editor(input, done));
  return {
    ...toRefs(editor),
    allowed: computed(() => editor.allowed),
    // 原档一次性定位已消费时，列表重开的草稿仍显示返聘标题。
    rehire: computed(
      () =>
        !!(input.former || editor.baseline.draft?.content?.rehireEmploymentNo),
    ),
    target: computed(() => editor.target),
    post: computed(() => editor.post),
    dirty: computed(() => editor.dirty),
    comparison: computed(() => editor.compare()),
    problem,
    read: () => editor.read(),
    prepare: () => editor.prepare(),
    checkLogin: () => editor.checkLogin(),
    selectAccount: (checked: boolean) => editor.selectAccount(checked),
    change: (changes: Values) => editor.change(changes),
    save: (draft: boolean) => editor.save(draft),
    resolve: (keep: boolean) => editor.resolve(keep),
    refresh: () => editor.refresh(),
    recheck: () => editor.save(editor.draftOnly, true),
  };
}
