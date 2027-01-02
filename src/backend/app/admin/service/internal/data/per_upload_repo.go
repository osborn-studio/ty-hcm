// 首块前登记原意图，按同一根上传继承服务器期限。
package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// UploadRepo 依赖上游按统一锁序复核登录人、目标、模板、指令和已受理情况。
type UploadRepo struct {
	Store SecretRepo                                       // 资料库及独立密钥
	Guard func(context.Context, *ent.Tx, UploadPlan) error // 先锁业务对象并重验授权，缺失即拒绝
	now   func() time.Time                                 // 仅供隔离测试控制截止点
}

// UploadPlan 由可信会话、原业务和声明构建，不接受原始文件名。
type UploadPlan struct {
	Case, Person int64  // 由上游受控来源指定的原单和人员，导入前可为空。
	Tenant       int64  // 所属企业
	Book         int64  // 收件账套
	Member       int64  // 当前成员
	Binding      int64  // 实际绑定
	Actor        string // 操作者
	Principal    string // 被代理人
	Command      int64  // 已登记的全局唯一上传命令
	Target       string // 稳定业务对象和模板意图
	Category     string // 材料槽位或导入
	Sequence     int32  // 同类序号
	Edition      int64  // 材料或模板版本
	Extension    string // 规范扩展名
	Size         int64  // 声明全件字节数
	Digest       string // 声明完整内容摘要
}

// UploadTicket 可回查的进度，不能当成读取凭据。
type UploadTicket struct {
	ID       int64     // 上传尝试号
	Root     int64     // 首传号
	Attempt  int32     // 尝试序号
	First    time.Time // 服务端首传时间
	Deadline time.Time // 报告、续传和未归属件统一截止
	State    string    // 受理状态
}

// clock 统一使用绝对时刻，不依赖运行主机时区。
func (r UploadRepo) clock() time.Time {
	if r.now != nil {
		return r.now().UTC()
	}
	return time.Now().UTC().Truncate(time.Microsecond)
}

// identified 暂存之前必须明确选账、人员、命令和挂接对象。
func (p UploadPlan) identified() bool {
	return p.Tenant > 0 && p.Book > 0 && p.Member > 0 && p.Binding > 0 && p.Actor != "" && p.Command > 0 && p.Target != ""
}

// valid 禁止零字节、超限或无法验真的声明进入暂存区。
func (p UploadPlan) valid() bool {
	if !p.identified() || !itemCode.MatchString(p.Category) || p.Sequence <= 0 || p.Edition <= 0 || p.Size <= 0 || p.Size > per.MaterialLimit || !digestCode.MatchString(p.Digest) {
		return false
	}
	// 新导入只收无宏工作簿，照片与材料另验结构。
	if p.Category == "IMPORT" {
		return p.Extension == "xlsx"
	}
	return p.Extension == "png" || p.Extension == "jpeg" || p.Extension == "jpg" || p.Extension == "pdf"
}

// prefix 仅按稳定业务意图归并，改名、改格式、换摘要和重试不产生新时钟。
func (p UploadPlan) prefix() string {
	return sumText([]byte(fmt.Sprintf("%q/%s/%d/%d", p.Target, p.Category, p.Sequence, p.Edition))) + "/"
}

// key 单次尝试同时固定格式与字节边界。
func (p UploadPlan) key() string { return fmt.Sprintf("%s%s/%d", p.prefix(), p.Extension, p.Size) }

// guarded 所有接收阶段均锁定真实业务目标，不能凭历史票据进入。
func (r UploadRepo) guarded(ctx context.Context, p UploadPlan) (*ent.Tx, error) {
	if !p.valid() {
		return nil, roles.ErrInvalid
	}
	if r.Guard == nil || r.Store.DB == nil || r.Store.Keys == nil || r.Store.Keys.tenant != p.Tenant || r.Store.Keys.active["TEMP"] == 0 {
		return nil, errSecret
	}
	tx, err := r.Store.DB.Tx(ctx)
	if err != nil {
		return nil, errSecret
	}
	// 未授权或缺少命令依据必须回滚。
	if err = r.enter(ctx, tx, p); err != nil {
		cleanup.Finish(tx.Rollback)
		return nil, err
	}
	return tx, nil
}

// enter 锁内核对业务目标。等锁期间目标被别人改过时如实报冲突，其余依据不全一律拒绝。
func (r UploadRepo) enter(ctx context.Context, tx *ent.Tx, p UploadPlan) error {
	if p.Member != int64(r.Store.Session.MembershipID) {
		return roles.ErrForbidden
	}
	target := materialTarget{tenant: p.Tenant, book: p.Book, user: int64(r.Store.Session.UserID), binding: p.Binding, root: p.Case, person: p.Person}
	err := r.Store.lockRequest(ctx, tx, target)
	if err == nil {
		err = r.Guard(ctx, tx, p)
	}
	// 锁前后依据不一致与版本冲突同属后到的一方。
	if errors.Is(err, roles.ErrWorkSetChanged) || errors.Is(err, roles.ErrConflict) {
		return roles.ErrConflict
	}
	if err != nil {
		return roles.ErrForbidden
	}
	return nil
}

// locked 重载当前尝试，异常时释放授权和业务锁。
func (r UploadRepo) locked(ctx context.Context, p UploadPlan) (*ent.Tx, *ent.HcmPerUpload, error) {
	tx, err := r.guarded(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	row, err := r.current(ctx, tx, p)
	// 调用者只接收完全校验后的事务。
	if err != nil {
		cleanup.Finish(tx.Rollback)
		return nil, nil, err
	}
	return tx, row, nil
}

// Begin 首次占用与改错分别登记，事务成功前不收字节。
func (r UploadRepo) Begin(ctx context.Context, p UploadPlan) (UploadTicket, error) {
	tx, err := r.guarded(ctx, p)
	if err != nil {
		return UploadTicket{}, err
	}
	defer cleanup.Finish(tx.Rollback)
	row, err := r.begin(ctx, tx, p)
	// 未提交或结果未知时禁止据此上传。
	if err != nil {
		return UploadTicket{}, err
	}
	if tx.Commit() != nil {
		return UploadTicket{}, errSecret
	}
	return ticket(row), nil
}

// ticket 只返回进度，不泄露文件名、密钥、摘要或对象地址。
func ticket(row *ent.HcmPerUpload) UploadTicket {
	return UploadTicket{row.ID, row.RootID, row.Attempt, row.FirstAt, row.Deadline, row.State}
}

// begin 统一在目标锁内核对当前尝试，原件一经归属只可查进度。
func (r UploadRepo) begin(ctx context.Context, tx *ent.Tx, p UploadPlan) (*ent.HcmPerUpload, error) {
	last, err := tx.HcmPerUpload.Query().Where(up.TenantID(p.Tenant), up.BookID(p.Book), up.TargetKeyHasPrefix(p.prefix())).
		Order(up.ByFirstAt(sql.OrderDesc()), up.ByAttempt(sql.OrderDesc())).ForUpdate().First(ctx)
	now := r.clock()
	// 不存在才可取首传时刻，查询异常不能视为首次。
	if ent.IsNotFound(err) {
		return p.create(ctx, tx, UploadTicket{Root: p.Command, Attempt: 1, First: now})
	}
	if err != nil {
		return nil, errSecret
	}
	return p.continueUpload(ctx, tx, last, now)
}

// continueUpload 受理记录不重新开启，换根必须原尝试已过期且业务核准未受理。
func (p UploadPlan) continueUpload(ctx context.Context, tx *ent.Tx, last *ent.HcmPerUpload, now time.Time) (*ent.HcmPerUpload, error) {
	if last.CommandID == p.Command {
		return p.replay(last, now)
	}
	// 已受理或无法确定原归属时保持关闭。
	if last.State == "ATTACHED" || !p.owner(last) {
		return nil, roles.ErrConflict
	}
	if !now.Before(last.Deadline) {
		return p.create(ctx, tx, UploadTicket{Root: p.Command, Attempt: 1, First: now})
	}
	return p.correct(ctx, tx, last)
}

// owner 核对实际成员和代理双方。
func (p UploadPlan) owner(v *ent.HcmPerUpload) bool {
	return v.ActorKey == p.Actor && v.MemberID == p.Member && v.BindingID == p.Binding &&
		(v.PrincipalKey == nil && p.Principal == "" || v.PrincipalKey != nil && *v.PrincipalKey == p.Principal)
}

// replay 同指令重放须完全同义，过期未归属的尝试不能再使用。
func (p UploadPlan) replay(row *ent.HcmPerUpload, now time.Time) (*ent.HcmPerUpload, error) {
	if !p.owner(row) || row.ExpectedDigest != p.Digest || row.TargetKey != p.key() {
		return nil, roles.ErrConflict
	}
	// 已归单回查不恢复临时材料。
	if row.State != "ATTACHED" && (row.State != "RECEIVING" || !now.Before(row.Deadline)) {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// correct 旧尝试当即封闭，改错继承最初的上传时刻。
func (p UploadPlan) correct(ctx context.Context, tx *ent.Tx, last *ent.HcmPerUpload) (*ent.HcmPerUpload, error) {
	n, err := tx.HcmPerUpload.Update().Where(up.ID(last.ID), up.Version(last.Version), up.State("RECEIVING")).
		SetState("EXPIRED").AddVersion(1).Save(ctx)
	if err != nil || n != 1 {
		return nil, roles.ErrConflict
	}
	return p.create(ctx, tx, UploadTicket{Root: last.RootID, Attempt: last.Attempt + 1, First: last.FirstAt})
}

// create 每份上传指令只用一次，全局命令号可在首传插入时同时确定自身和根。
func (p UploadPlan) create(ctx context.Context, tx *ent.Tx, t UploadTicket) (*ent.HcmPerUpload, error) {
	b := tx.HcmPerUpload.Create().SetID(p.Command).SetTenantID(p.Tenant).SetBookID(p.Book).
		SetMemberID(p.Member).SetBindingID(p.Binding).SetActorKey(p.Actor).SetCommandID(p.Command).
		SetRootID(t.Root).SetAttempt(t.Attempt).SetTargetKey(p.key()).SetExpectedDigest(p.Digest).
		SetFirstAt(t.First).SetDeadline(t.First.Add(24 * time.Hour)).SetState("RECEIVING")
	// 非代理场景不填代理人。
	if p.Principal != "" {
		b.SetPrincipalKey(p.Principal)
	}
	row, err := b.Save(ctx)
	if err != nil {
		return nil, errSecret
	}
	return row, nil
}
