// 角色成员页与用户详情共用 UpdateUser 的单一关系变更入口。
import type { MemberAccess } from '../../directory/capabilities';
import type { Row } from '../../directory/model';

import { listDirectory, saveDirectory } from '#/api/composables/directory';

import { canEditUserRole } from '../../directory/capabilities';
import { change } from '../../directory/model';

// 每次只确认一名成员，失败后保留相同的用户版本与操作标识。
interface Pending {
  actor: number; // 发起人，换号后原待办不得继续
  current: Row; // 已验证的原始用户
  assign: boolean; // 加入或移出
  key: string; // 请求号
}

// 同一次打开必须取得双方一致的成员关系，不能将不可见账号当成未分配。
function consistent(role: Row, users: Row[]) {
  const assigned = new Set(role.memberIds);
  for (const user of users) {
    if (!user.id || !role.id) return false;
    const active = user.roleIds?.includes(role.id) ?? false;
    if (active !== assigned.delete(user.id)) return false;
  }
  return assigned.size === 0;
}

// 服务端按当前会话逐次鉴权，机构关系和账号状态不作为此次编辑字段。
export class MemberSession {
  private readonly access: () => MemberAccess; // 每次操作重新检查当前授权
  private sequence = 0; // 离开页面后丢弃迟到响应
  busy = false; // 读取或保存期间禁止并发操作
  issue = ''; // 错误原因的本地文案键
  pending?: Pending; // 未提交或待重试的关系变更
  projected?: Row; // 当前选择须在账套分配中办理的账号
  role?: Row; // 当前角色
  users: Row[] = []; // 已授权用户

  // 不在打开抽屉时固定经办人权限。
  constructor(access: () => MemberAccess) {
    this.access = access;
  }

  // 403 清除原数据，409 冻结原请求，网络异常允许同键重试。
  private fail(error: unknown, fallback: string) {
    const status = Number((error as { code?: number } | null)?.code);
    if (status === 403 || status === 401) return this.reset('denied');
    this.issue = status === 409 ? 'conflict' : fallback;
  }

  // 从已获权的原始角色集合增减单项，不替换其他关系。
  private payload() {
    const id = this.role?.id;
    if (!id || !this.pending) return;
    const { current, assign, key } = this.pending;
    if (!this.editable(current)) return;
    const ids = current.roleIds ?? [];
    const roleIds = assign ? [...ids, id] : ids.filter((other) => other !== id);
    return change('user', current, { ...current, roleIds }, key);
  }

  // 重新获取用户和角色，不以本地推算结果更新成员数量。
  private async read(target: Row, seq: number) {
    const [roles, users] = await Promise.all([
      listDirectory('role', { all: true, keyword: target.code }),
      listDirectory('user', { all: true }),
    ]);
    if (seq !== this.sequence) return;
    if (!this.access().readable) return this.reset('denied');
    // 以编号和关联集合核验读取结果。
    const selected = roles.items?.find((r) => r.id === target.id);
    if (!selected || !consistent(selected, users.items ?? []))
      return this.reset('conflict');
    this.role = selected;
    this.users = users.items ?? [];
    this.pending = undefined;
    this.issue = '';
  }

  // 跨账套或历史投影由后端复核，撤回本地待办，不推断其他账套明细。
  private rejectSave(error: unknown, books: boolean) {
    const rejected = error as { code?: number; reason?: string } | null;
    if (
      books &&
      rejected?.code === 409 &&
      rejected.reason === 'DIRECTORY_IN_USE'
    ) {
      this.projected = this.pending?.current;
      this.pending = undefined;
      this.issue = '';
      return;
    }
    this.fail(error, 'retry');
  }

  // 用户已保存，重取两侧并核对目标账号的最终关联。
  private async verify(role: Row, pending: Pending) {
    await this.open(role);
    if (!this.role) return false;
    const user = this.users.find((item) => item.id === pending.current.id);
    if (!user || this.checked(user) !== pending.assign) {
      this.reset('conflict');
      return false;
    }
    return true;
  }

  // 仅查询本次勾选的账号，避免批量读取敏感资料。切换页面后忽略迟到回执。
  async check(row: Row, lookup: (id: number) => Promise<boolean | undefined>) {
    if (this.busy || this.issue || !row.id || !this.editable(row)) return;
    const seq = this.sequence;
    this.busy = true;
    this.projected = undefined;
    try {
      const managed = await lookup(row.id);
      if (seq !== this.sequence) return;
      if (managed === undefined) return this.reset('conflict');
      if (managed) {
        this.projected = row;
        return;
      }
      this.busy = false;
      this.toggle(row);
    } catch (error) {
      if (seq === this.sequence) this.fail(error, 'failure');
    } finally {
      if (seq === this.sequence) this.busy = false;
    }
  }

  // 活跃关联以角色和用户两边已核对的编号为准。
  checked(row: Row) {
    if (this.pending?.current.id === row.id && this.pending)
      return this.pending.assign;
    return Boolean(this.role?.id && row.roleIds?.includes(this.role.id));
  }

  // 限定当前候选中的账号，角色和用户均需生效且不受保护。
  editable(row: Row) {
    const role = this.role;
    if (
      !role?.id ||
      role.protected ||
      role.code === 'platform:admin' ||
      role.status !== 'ON' ||
      !row.id
    )
      return false;
    if (row.status !== 'NORMAL' || !/^\d+$/.test(row.version ?? ''))
      return false;
    return canEditUserRole(this.access(), row);
  }

  // 以真实角色编号匹配，名称和编码都不作为授权依据。
  async open(target: Row) {
    this.reset();
    if (!this.access().readable || !target.id) return this.reset('denied');
    const seq = this.sequence;
    this.busy = true;
    try {
      await this.read(target, seq);
    } catch (error) {
      if (seq === this.sequence) this.fail(error, 'failure');
    } finally {
      if (seq === this.sequence) this.busy = false;
    }
  }

  // 退出、失权及切换角色均销毁原始数据与提交凭据。
  reset(issue = '') {
    this.sequence++;
    this.issue = issue;
    this.pending = undefined;
    this.projected = undefined;
    this.role = undefined;
    this.users = [];
    this.busy = false;
  }

  // 仅用用户原始版本和 roleIds 掩码调用共享服务。回读失败时禁止再发一次写操作。
  async save(books = false) {
    if (this.busy || (this.issue && this.issue !== 'retry')) return;
    const scope = this.access();
    if (this.pending && (!scope.writable || scope.actor !== this.pending.actor))
      return this.reset('denied');
    const payload = this.payload();
    if (!payload || !this.role || !this.pending) return;
    const seq = this.sequence;
    this.busy = true;
    try {
      // 业务回执通过后仍需确认双向状态一致。
      await saveDirectory('user', payload);
      if (seq !== this.sequence) return;
      return await this.verify(this.role, this.pending);
    } catch (error) {
      if (seq === this.sequence) this.rejectSave(error, books);
    } finally {
      if (seq === this.sequence) this.busy = false;
    }
  }

  // 再次点击同一人取消待办，不能用第二人覆盖未保存的首个请求。
  toggle(row: Row) {
    if (this.busy || this.issue) return;
    if (this.pending) {
      if (this.pending.current.id === row.id) this.pending = undefined;
      return;
    }
    // 使用授权列表中的原始用户和版本。
    const current = this.users.find((item) => item.id === row.id);
    if (!current || !this.editable(current)) return;
    this.pending = {
      actor: this.access().actor,
      current,
      assign: !this.checked(current),
      key: crypto.randomUUID(),
    };
  }
}
