// 专用会话只输出本人单据定位，不带角色、选账或工资范围。
package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/pkg/entgo/viewer"
)

// ErrEntryHidden 隐藏不可见目标。
var ErrEntryHidden = errors.New("PER_ENTRY_HIDDEN")

// ErrEntryClosed 本人自己的单已经取消，写入时如实提示状态已变化。它仍属于不可见，读取不会因此放宽。
var ErrEntryClosed = fmt.Errorf("%w: 本人单据已取消", ErrEntryHidden)

// EntryScope 仅供本人入口在业务锁内复核身份、单据、附件归属和修订。
type EntryScope struct {
	Tenant  uint32 // 平台企业
	Book    int64  // 来自授权原单
	User    uint32 // 已核账号
	Member  uint32 // 有效主成员
	Binding int64  // 本人绑定
	Epoch   int64  // 当前代次
	Case    int64  // 本人原单
	Access  int64  // 办理关联
	Version int64  // 访问版本
	State   string // 仅供本人投影当前访问状态
}

// entryPurpose 在同一身份快照中确定目的，已有会话用途变化必须重登。
func (m *Manager) entryPurpose(ctx context.Context, a Actor, s *session) (Actor, error) {
	dedicated, err := m.db.HcmPerEntryAccess.Query().Where(e.TenantID(int64(a.TenantID)), e.UserID(int64(a.UserID)),
		e.Epoch(a.Epoch), e.Dedicated(true), e.StateNEQ("INVALID")).Exist(ctx)
	if err != nil {
		return Actor{}, queryError(err)
	}
	// 首次登录之前尚无期限，刷新不可升级为普通会话。
	if !s.deadline.IsZero() && s.entryOnly != dedicated {
		return Actor{}, ErrUnauthenticated
	}
	a.entryOnly = dedicated
	return a, nil
}

// EntrySession 只接受访问凭据，每次读取结束时重新确认尚未退出或轮换。
func (m *Manager) EntrySession(ctx context.Context, token string, caseID int64, action string) (EntryScope, error) {
	return withEntrySession(ctx, m, token, func(ctx context.Context, view *Manager, k EntryScope) (EntryScope, error) {
		k.Case = caseID
		return view.entryAccess(ctx, k, action)
	})
}

// entryRead 身份只来自当前会话，列表及逐单读取共享快照。
type entryRead[T any] func(context.Context, *Manager, EntryScope) (T, error)

// withEntrySession 读取前后都检查令牌，退出或轮换不能带出任何信息。
func withEntrySession[T any](ctx context.Context, m *Manager, token string, read entryRead[T]) (T, error) {
	var zero T
	k := sha256.Sum256([]byte(token))
	s := m.lookup(k)
	if s == nil || s.access != k || !m.now().Before(s.expires) {
		return zero, ErrUnauthenticated
	}
	// 传入的单号不能用来切换成员、账套或绑定。
	out, err := entrySnapshot(viewer.NewSystemViewerContext(ctx), m, s, read)
	if m.lookup(k) != s || !m.now().Before(s.expires) {
		return zero, ErrUnauthenticated
	}
	return out, err
}

// entrySnapshot 在同一只读快照验证平台账号、成员、代次和入口。
func entrySnapshot[T any](ctx context.Context, m *Manager, s *session, read entryRead[T]) (T, error) {
	var zero T
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return zero, queryError(err)
	}
	defer cleanup.Finish(tx.Rollback)
	view := &Manager{db: tx.Client(), now: m.now}
	a, err := view.verified(ctx, s)
	if err != nil {
		return zero, err
	}
	// 未核绑定即使持有登录凭据也不能读单。
	if s.binding <= 0 || a.MembershipID == 0 {
		return zero, ErrUnauthenticated
	}
	scope := EntryScope{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID, Binding: s.binding, Epoch: a.Epoch}
	return read(ctx, view, scope)
}

// entryAccess 先按当前身份限定集合，缺失与他人单据同样拒绝。
func (m *Manager) entryAccess(ctx context.Context, k EntryScope, action string) (EntryScope, error) {
	row, err := m.myEntries(k).Where(e.CaseID(k.Case)).Only(ctx)
	if err != nil {
		return EntryScope{}, entryError(err)
	}
	closed := entryClosed(row, action)
	if !closed && !entryAction(row, action) {
		return EntryScope{}, ErrEntryHidden
	}
	k.Book, k.Access, k.Version, k.State = row.BookID, row.ID, row.Version, row.State
	k, err = m.ownedEntry(ctx, k)
	// 归属和在职范围都核过，才说明本人的单已取消。
	if err == nil && closed {
		return EntryScope{}, ErrEntryClosed
	}
	return k, err
}

// ownedEntry 校验真实所属原单。正文和附件还须按本单当前进度及归属二次复核。
func (m *Manager) ownedEntry(ctx context.Context, k EntryScope) (EntryScope, error) {
	hidden, err := (EntryCut{Tenant: int64(k.Tenant), At: m.now()}).Ended(ctx, m.db, []int64{k.Case})
	if err != nil {
		return EntryScope{}, queryError(err)
	}
	if hidden[k.Case] {
		return EntryScope{}, ErrEntryHidden
	}
	return m.confirmEntry(ctx, k)
}

// confirmEntry 已知编号也须存在相同企业和原账套的实际人事单。
func (m *Manager) confirmEntry(ctx context.Context, k EntryScope) (EntryScope, error) {
	ok, err := m.db.HcmCase.Query().Where(hcmcase.ID(k.Case), hcmcase.TenantID(int64(k.Tenant)), hcmcase.BookID(k.Book),
		hcmcase.BusinessCode("PER")).Exist(ctx)
	if err != nil {
		return EntryScope{}, queryError(err)
	}
	if !ok {
		return EntryScope{}, ErrEntryHidden
	}
	return k, nil
}

// entryError 关系缺失或歧义统一由服务映射为不可见。
func entryError(err error) error {
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return ErrEntryHidden
	}
	return ErrUnavailable
}

// entryAction 取消仅剩状态，本人下载必须走本单附件服务，未列目的全部拒绝。
func entryAction(r *ent.HcmPerEntryAccess, action string) bool {
	if r.State == "CANCELLED" {
		return r.ExpiresAt != nil && action == "STATUS"
	}
	if r.State != "WRITABLE" && r.State != "READ_ONLY" {
		return false
	}
	// 只读单不允许补交或确认。
	switch action {
	case "STATUS", "DETAIL", "DOWNLOAD":
		return true
	default:
		return r.State == "WRITABLE" && entryWrite(action)
	}
}

// entryWrite 员工在本人入口能做的写入，未列明的动作一律不算。
func entryWrite(action string) bool {
	switch action {
	case "SAVE", "SUBMIT", "SUPPLEMENT", "CONFIRM", "DISPUTE", "UPLOAD":
		return true
	default:
		return false
	}
}

// entryClosed 取消与本人写入前后脚到达时，后到的写入得到冲突提示。正文和附件的读取仍按不可见处理。
func entryClosed(r *ent.HcmPerEntryAccess, action string) bool {
	return r.State == "CANCELLED" && r.ExpiresAt != nil && entryWrite(action)
}
