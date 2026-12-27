// 资料权限使用原平台授权、企业锁和命令重放。密封设施只由可信进程注入。
package directory

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	st "go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// fieldVaultKey 不接收请求头、客户端密钥版本或原文回退。
type fieldVaultKey struct{}

// WithFieldVault 由库外设施在受控上下文中提供已经核准的企业密封器。
func WithFieldVault(ctx context.Context, v *per.Envelope) context.Context {
	return context.WithValue(ctx, fieldVaultKey{}, v)
}

// fieldTarget 限定本次授权对象及需预先发现账号的成员。
type fieldTarget struct {
	company string   // 公司业务编码
	admin   bool     // 是否为管理员指定动作
	write   bool     // 是否有受理凭据
	members []uint32 // 本次拟指定的成员
}

// fieldSession 企业锁内本次操作的全部有效依据。
type fieldSession struct {
	*workSession                          // 原授权事务
	fieldTarget                           // 目标公司
	vault        *per.Envelope            // 原因密封器
	stores       []uint32                 // 公司当前门店及总部
	day          string                   // 企业当日
	orgProof     string                   // 组织及账套范围摘要
	current      []*ent.HcmPerStewardship // 尚未主动撤销的任期
	active       map[uint32]string        // 有效负责人对应归并后的自然人
	aliases      map[string]string        // 归并别名索引
	people       map[uint32]string        // 有效成员与归并后的自然人
}

// fieldWork 与审批共用命令事务，失联重试只允许重新验权并按原号查证。
func fieldWork[T any](ctx context.Context, w Workflow, q fieldTarget, run func(*fieldSession) (*T, error)) (*T, error) {
	if !matchKey(q.company) {
		return nil, ErrInvalid
	}
	a := w.Editor.Actor
	work := q.fieldCommand(a.TenantID)
	// 锁内再次建立授权，失败时丢弃整个未提交的响应。
	var out *T
	work.op.Run = func(c context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		x := &workSession{ctx: c, subject: w.User, command: work.cmd, Editor: roles.Editor{Actor: a, Tx: tx, AccountSnapshot: s}}
		session, err := q.authorize(x, w)
		if err == nil {
			out, err = run(session)
		}
		return err
	}
	if err := work.execute(ctx, SelfAccess{Store: w.Editor.Access, User: w.User}, a); err != nil {
		return nil, workError(err)
	}
	return out, nil
}

// fieldCommand 只有写入使用受理保护，预览后仍然需要重新锁定。
func (q fieldTarget) fieldCommand(tenant uint32) commandWork {
	if !q.write {
		return commandWork{}
	}
	op := roles.AccountOperation{Write: true, Related: q.related(tenant)}
	return commandWork{cmd: &perstore.Command{}, op: op}
}

// related 有在途单据时本人及到岗资格遍及本企业当前团队，查全候选账号后交企业锁排序。
func (q fieldTarget) related(tenant uint32) func(context.Context, *ent.Tx) ([]uint32, error) {
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		members := tx.Membership.Query().Where(membership.TenantID(tenant), membership.UserIDGT(0))
		pending, err := tx.HcmPerDocket.Query().Where(d.TenantID(int64(tenant)), d.CompanyKey(q.company)).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if q.admin || !pending {
			// 配置管理员或没有在途单据时，只需核对本次指定的成员。
			ids, err := q.nominees(ctx, tx, tenant)
			if err != nil {
				return nil, err
			}
			members.Where(membership.IDIn(ids...))
		}
		return fieldAccounts(ctx, members)
	}
}

// fieldAccounts 平台账号按升序交由统一锁复查。
func fieldAccounts(ctx context.Context, members *ent.MembershipQuery) ([]uint32, error) {
	rows, err := members.Order(ent.Asc(membership.FieldID)).Select(membership.FieldUserID).All(ctx)
	if err != nil {
		return nil, err
	}
	users := make([]uint32, len(rows))
	for i, m := range rows {
		users[i] = *m.UserID
	}
	return users, nil
}

// nominees 指定动作同时保护现有成员和新名单。
func (q fieldTarget) nominees(ctx context.Context, tx *ent.Tx, tenant uint32) ([]uint32, error) {
	rows, err := tx.HcmPerStewardship.Query().Where(st.TenantID(int64(tenant)), st.CompanyKey(q.company), st.EndedAtIsNil()).Select(st.FieldMemberID).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := slices.Clone(q.members)
	for _, r := range rows {
		ids = append(ids, uint32(r.MemberID))
	}
	return ids, nil
}

// authorize 指定资格与资料设置资格相互独立，均不改变业务授权。
func (q fieldTarget) authorize(x *workSession, w Workflow) (*fieldSession, error) {
	if q.admin && !x.Actor.Admin {
		return nil, ErrForbidden
	}
	if err := x.loadWorkTeam(w, q.admin); err != nil {
		return nil, err
	}
	if x.me == nil || q.admin && !x.config {
		return nil, ErrForbidden
	}
	v, _ := x.ctx.Value(fieldVaultKey{}).(*per.Envelope)
	s := &fieldSession{workSession: x, fieldTarget: q, vault: v}
	// 先核实际指定，再检查门店，避免暴露无权公司的版号及内容。
	if err := s.loadStewards(); err != nil {
		return nil, err
	}
	if !q.admin && s.active[x.Actor.MembershipID] == "" {
		return nil, ErrForbidden
	}
	return s, s.loadStores()
}
