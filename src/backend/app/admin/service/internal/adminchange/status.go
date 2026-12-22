// Package adminchange 办理受保护管理角色，受控恢复没有网络入口。
package adminchange

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// Store 不保存管理资格，仅缓存短期票据摘要和待确认意图。
type Store struct {
	access *roles.Store       // 复用企业锁和管理范围复验
	mu     sync.Mutex         // 仅保护预览
	drafts map[[32]byte]draft // 非持久，重启后须重新预览
}

// New 由编译期依赖注入装配。
func New(r *roles.Store) *Store { return &Store{access: r, drafts: make(map[[32]byte]draft)} }

// state 只在当前事务内持有查询事实。
type state struct {
	adminwrite.Input
	ctx      context.Context  // 系统查询上下文
	tx       *ent.Tx          // 提交或回滚由调用方控制
	view     *api.AdminStatus // 原覆盖、上限、人员
	manager  string           // 已核实的管理人自然人键
	source   string           // 当前目录版本
	evidence string           // 受理依据
}

// within 写入在取得双方账号、企业和账套锁后执行。
func (s *Store) within(ctx context.Context, a roles.Actor, op roles.AccountOperation, run func(*state) error) error {
	op.Run = func(ctx context.Context, tx *ent.Tx, q roles.AccountSnapshot) error {
		v := &state{ctx: viewer.NewSystemViewerContext(ctx), tx: tx, view: &api.AdminStatus{GuardVersion: q.Guard}}
		v.Actor, v.Now = a, q.Now.UTC().Truncate(time.Microsecond)
		return run(v)
	}
	return s.access.WithAccounts(ctx, a, op)
}

// Read 所有时间均以当前账套和同一个锁后时刻为准。
func (s *Store) Read(ctx context.Context, a roles.Actor, q *api.AdminQuery) (*api.AdminStatus, error) {
	if q == nil {
		return nil, roles.ErrInvalid
	}
	var out *api.AdminStatus
	err := s.within(ctx, a, roles.AccountOperation{}, func(v *state) error {
		if err := v.load(q.UserId); err != nil {
			return err
		}
		out = v.view
		return nil
	})
	return out, err
}

// stamp 空值代表不适用，不将零值日期发给客户端。
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// scope 与管理时间线使用同一账套键。
func (v *state) scope() continuity.Scope {
	return continuity.Scope{TenantID: v.Actor.TenantID, Key: fmt.Sprint(v.Actor.BookID)}
}

// load 企业级管理状态无需选定候选人。
func (v *state) load(id uint32) error {
	book, err := v.tx.HcmBook.Get(v.ctx, v.Actor.BookID)
	if err != nil {
		return err
	}
	v.view.BookName = book.Name
	v.view.UserId = id
	v.view.Self = id == v.Actor.UserID
	rows, err := adminscope.Timeline(v.ctx, v.tx.Client(), v.Actor.TenantID, v.Now)
	if err != nil {
		return err
	}
	v.coverage(rows)
	if id == 0 {
		return nil
	}
	if err = v.ceiling(); err != nil {
		return err
	}
	return v.candidate(id)
}

// coverage 只展示所选人的时段；已开始的区间从当前时刻算起。
func (v *state) coverage(rows []continuity.Window) {
	key := v.scope()
	gap, _ := continuity.FirstGap(key, v.Now, rows)
	v.view.GapAt = stamp(gap)
	var own []continuity.Window
	for _, w := range rows {
		if w.TenantID != key.TenantID || w.Scope != key.Key {
			continue
		}
		if w.UserID == v.Actor.UserID {
			own = append(own, w)
		}
		if w.UserID == v.view.UserId {
			if !w.Start.After(v.Now) {
				w.Start = time.Time{}
			}
			v.view.Windows = append(v.view.Windows, &api.AdminWindow{From: stamp(w.Start), Until: stamp(w.End)})
		}
	}
	end, _ := continuity.FirstGap(key, v.Now, own)
	v.view.ActorUntil = stamp(end)
}

// ceiling 新管理员只能在本账套平台管理授权的有效期以内获得权限。
func (v *state) ceiling() error {
	a := v.Actor
	g, err := v.tx.HcmGrant.Query().Where(hcmgrant.TenantID(int64(a.TenantID)), hcmgrant.BookID(a.BookID),
		hcmgrant.RuleKey("hcm:platform:manage"), hcmgrant.Effect("ALLOW"), hcmgrant.MenuEnabled(true),
		hcmgrant.ValidFromLTE(v.Now), hcmgrant.ValidUntilGT(v.Now),
		hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(v.Now))).Only(v.ctx)
	if err != nil {
		return err
	}
	end := g.ValidUntil
	if g.RevokedAt != nil && g.RevokedAt.Before(end) {
		end = *g.RevokedAt
	}
	v.view.CeilingUntil = stamp(end)
	return nil
}

// account 账号须属于当前账套的企业，跨企业标识不能用于查询。
func (v *state) account(id uint32) (accountdirectory.Row, error) {
	a := v.Actor
	r, err := accountdirectory.One(v.ctx, v.tx.Client(), accountdirectory.Scope{TenantID: a.TenantID, BookID: a.BookID, At: v.Now, Shared: v.Actor.RequireShared}, id)
	if errors.Is(err, accountdirectory.ErrNotFound) {
		return r, roles.ErrNotFound
	}
	return r, err
}

// candidate 显示核准姓名，避免把相似的登录名当成接替人。
func (v *state) candidate(id uint32) error {
	row, err := v.account(id)
	if err != nil {
		return err
	}
	v.Target = row
	v.view.Username = row.Username
	v.view.PersonKey = row.PersonKey
	if v.view.Self || row.Status != "NORMAL" {
		return nil
	}
	if err = v.identify(); err != nil {
		return err
	}
	v.options()
	return nil
}

// options 只在已核验的独立身份之间提供授权入口。
func (v *state) options() {
	if v.manager == "" || v.manager == v.view.PersonKey {
		return
	}
	if len(v.view.Windows) > 0 {
		v.view.Actions = []string{"REMOVE"}
		// 已失去核准的人员仍可被撤下，但不能成为指定接替者。
		if v.evidence != "" || v.Target.PersonKey == "" {
			v.view.Actions = []string{"HANDOVER", "REMOVE"}
		}
	} else if v.evidence != "" && v.Target.BindingID > 0 {
		v.view.Actions = []string{"ADD"}
	}
}

// identify 原始管理员可由初始核准映射识别，后续管理员必须与当前绑定一致。
func (v *state) identify() error {
	a := v.Actor
	me, err := v.account(a.UserID)
	if err != nil {
		return err
	}
	cat, err := scopecatalog.Load(a.TenantID, a.BookID)
	if err != nil {
		return err
	}
	v.source = cat.Version
	v.manager = principal(me.PersonKey, cat.ManagerKey(a.UserID))
	return v.matchTarget(cat)
}

// principal 管理人已有人员关联时，不得借用不符的目录记录。
func principal(person, key string) string {
	if person == "" {
		return key
	}
	if key != "" && person != key {
		return ""
	}
	return person
}

// matchTarget 已有人员关联使用核准人员目录。
func (v *state) matchTarget(cat scopecatalog.Catalog) error {
	// 仅对已获权的初始管理员可使用旧映射核验撤下或接替。
	if v.Target.PersonKey == "" {
		v.view.PersonKey = cat.ManagerKey(v.Target.ID)
		if v.view.PersonKey == "" {
			v.manager = ""
		}
		return nil
	}
	// 对候选人执行与经办人一致的身份核验，防止交给无法办理的账号。
	if principal(v.Target.PersonKey, cat.ManagerKey(v.Target.ID)) == "" {
		return nil
	}
	return v.person()
}

// person 既有绑定不替代当前人员证据，失效时不得增设。
func (v *state) person() error {
	p, err := accounts.VerifiedPerson(v.Actor.TenantID, v.Actor.BookID, v.Target.PersonKey)
	if err == nil {
		v.view.PersonName = p.Name
		v.evidence = p.EvidenceRef
	} else if !errors.Is(err, accounts.ErrInvalid) {
		return err
	}
	return nil
}
