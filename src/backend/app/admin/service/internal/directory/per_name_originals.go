// 为同名核查装配真实原件查阅，独立用途不产生审批核看回执。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameOriginals 每个动作都由当前核查来源和实时授权构造。
type NameOriginals struct {
	Review    NameReview                                                                            // 经原单锁重读的经办链、整组候选及单一核查人
	Store     data.SecretRepo                                                                       // 资料密封仓储
	Authorize func(context.Context, *ent.Tx, per.ViewRoute, per.OriginalSet) (per.ViewGrant, error) // 职责范围和授权时钟
}

// Repo 复用 0021 的传送、逐块复权、用途截止和原件验读。
func (a NameOriginals) Repo() data.ViewRepo {
	return data.ViewRepo{Store: a.Store, Revision: a.revision, Pool: a.pool, Authorize: a.Authorize}
}

// nameOriginalSource 一个核对行对应的来源适配器、当前行和来源原单。
type nameOriginalSource struct {
	Source data.NameSource   // 来源适配器
	Row    *ent.HcmPerReview // 当前核对行
	Docket *ent.HcmPerDocket // 来源原单
}

// source 按核对行找来源原单和适配器，来源类别不写死在共用入口。
func (a NameOriginals) source(ctx context.Context, db *ent.Client) (nameOriginalSource, error) {
	q := a.Review
	s, o := q.Command.Set, q.Operator
	// 明文原件只返回给本次实际登录的办理人。
	if db == nil || a.Store.Session.UserID != o.Actor.UserID || a.Store.Session.MembershipID != o.Actor.MembershipID {
		return nameOriginalSource{}, roles.ErrForbidden
	}
	row, err := db.HcmPerReview.Query().Where(r.ID(q.Command.Review), r.TenantID(s.Tenant), r.BookID(s.Book), r.RevisionID(s.Revision), r.Kind("NAME")).Only(ctx)
	if err != nil {
		return nameOriginalSource{}, roles.ErrForbidden
	}
	// 核对行所属原单必须已注册对应来源适配器。
	src, d, err := data.NameSourceForReview(ctx, db, row)
	if err != nil || d == nil {
		return nameOriginalSource{}, roles.ErrForbidden
	}
	return nameOriginalSource{Source: src, Row: row, Docket: d}, nil
}

// route 定位键取本修订来源原单的实际办理信息，拒绝另一登录用户的池行。
func (a NameOriginals) route(ctx context.Context, db *ent.Client) (per.ViewRoute, error) {
	q := a.Review
	s, o := q.Command.Set, q.Operator
	found, err := a.source(ctx, db)
	if err != nil {
		return per.ViewRoute{}, err
	}
	return per.ViewRoute{Tenant: s.Tenant, Book: s.Book, Case: found.Docket.CaseID, Revision: s.Revision, User: int64(o.Actor.UserID), Binding: o.Binding,
		Purpose: "NAME", Review: q.Command.Review, Generation: q.Command.Generation, Pool: q.Source.Pool, OwnerEpoch: found.Docket.OwnerEpoch}, nil
}

// Request 仅组装一个需要在传输事务重新核实的定位，不发放凭证或下载链接。
func (x NameOriginals) Request(ctx context.Context, id int64) (per.ViewRequest, error) {
	v, err := x.route(ctx, x.Store.DB)
	if err != nil {
		return per.ViewRequest{}, err
	}
	row, err := x.Store.DB.HcmPerAsset.Query().Where(a.ID(id), a.TenantID(v.Tenant), a.SupersededAtIsNil()).Only(ctx)
	if err != nil {
		return per.ViewRequest{}, roles.ErrForbidden
	}
	return per.ViewRequest{Route: v, Asset: id, Edition: row.Edition}, nil
}

// revision 授准、续传、完整交付和核看前全部重核同一人、原单及整组。
func (a NameOriginals) revision(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (per.OriginalSet, error) {
	v, err := a.route(ctx, tx.Client())
	if err != nil || q.Route != v {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	if err = a.current(ctx, tx); err != nil {
		return per.OriginalSet{}, err
	}
	// 逐件比对请求的资料编号和照片版，不能从其他候选借用。
	files, err := a.Review.Command.NameOriginalSet(ctx, tx, v, a.Store)
	if err != nil {
		return per.OriginalSet{}, err
	}
	// 内部留证时批量取全套，单次下载仍由 0021 拒绝零编号和多件。
	if q.Asset == 0 && q.Edition == 0 {
		return per.OriginalSet{Files: files}, nil
	}
	for _, file := range files {
		if file.ID == q.Asset && file.Edition == q.Edition {
			return per.OriginalSet{Files: []per.Original{file}}, nil
		}
	}
	return per.OriginalSet{}, roles.ErrForbidden
}

// current 资料路径已有公共人员锁，不在企业锁内再次寻找账号锁。
func (a NameOriginals) current(ctx context.Context, tx *ent.Tx) error {
	q := a.Review
	x := &workSession{ctx: ctx, Editor: roles.Editor{Tx: tx, Actor: q.Operator.Actor}}
	t, err := x.reviewParties(q.Command.Set.Revision)
	if err != nil {
		return err
	}
	// 原单办理链与当前组必须仍吻合，再重建来源查重条件。
	if err = q.current(t); err != nil {
		return err
	}
	found, err := a.source(ctx, tx.Client())
	if err != nil {
		return err
	}
	actual, err := found.Source.Query(ctx, tx, data.NameSourceInput{Review: found.Row, Docket: found.Docket, Store: a.Store, At: q.Operator.At})
	if err != nil || actual != q.Query {
		return roles.ErrConflict
	}
	return a.currentEvidence(ctx, tx, q, t)
}

// currentEvidence 比对组摘要和意见依据后，再按当前池授权检查核看资格。
func (a NameOriginals) currentEvidence(ctx context.Context, tx *ent.Tx, q NameReview, t *approvalTicket) error {
	changed, err := q.changed(t)
	if err != nil || changed {
		return roles.ErrConflict
	}
	return q.Command.CanViewName()
}

// pool 实际核查看过另一份资料或临时取得新来源都不能沿用旧身份。
func (a NameOriginals) pool(ctx context.Context, tx *ent.Tx, v per.ViewGrant) error {
	q := a.Review
	k := q.claim()
	if v.Group != q.Command.Set.Digest() || v.Source != q.Source.Key || v.Member != k.Member || v.Delegated != (k.Principal != "") {
		return roles.ErrForbidden
	}
	return q.Source.Require(ctx, tx, q.Command.Set.Tenant, k)
}

// Bind 真实记录不接受页面自报已看、新证、缺件或候选授权。
func (a NameOriginals) Bind() NameReview {
	q := a.Review
	q.Views = a
	q.Command.ProofFor = a.proofFor
	c := &q.Command.Check
	// 缺件核实标志由命令前已按服务端事实写入，不在绑定阶段清空。
	c.NewID, c.Allowed, c.Viewed = true, true, false
	return q
}

// packet 每次在同一事务重新装配，避免把前次授权跨命令复用。
func (a NameOriginals) packet(ctx context.Context, tx *ent.Tx) (data.NamePacket, error) {
	route, err := a.route(ctx, tx.Client())
	if err != nil {
		return data.NamePacket{}, err
	}
	return data.NamePacket{Repo: a.Repo(), Route: route, Command: a.Review.Command, Query: a.Review.Query}, nil
}

// CompleteOriginals 同名核查不能代替审批的齐件核验。
func (NameOriginals) CompleteOriginals(context.Context, *ent.Tx, ApprovalRevisions) (map[int64]bool, error) {
	return nil, roles.ErrForbidden
}

// RequireViewed 专用核看接口按实际业务定位检查全部凭证。
func (a NameOriginals) RequireViewed(ctx context.Context, tx *ent.Tx, r per.ViewRoute) error {
	p, err := a.packet(ctx, tx)
	if err != nil {
		return err
	}
	return p.RequireViewed(ctx, tx, r)
}

// Files 与传输共用实时回避、当前组、来源及用途核准，无件名单登记本次资料打开，不生成原件展示凭据。
func (a NameOriginals) Files(ctx context.Context, tx *ent.Tx) ([]per.Original, error) {
	p, err := a.packet(ctx, tx)
	if err != nil {
		return nil, err
	}
	return p.Originals(ctx, tx)
}

// Stamp 先复核当前经办和候选池，再将核看证据交给原命令。
func (a NameOriginals) Stamp(ctx context.Context, tx *ent.Tx) (int64, error) {
	if _, err := a.Review.lock(ctx, tx); err != nil {
		return 0, err
	}
	p, err := a.packet(ctx, tx)
	if err != nil {
		return 0, err
	}
	return p.Stamp(ctx, tx)
}

// proofFor 核对同一份证明的实际候选和本次变更意见。
func (a NameOriginals) proofFor(ctx context.Context, tx *ent.Tx, v data.NameEvidence) error {
	p, err := a.packet(ctx, tx)
	if err != nil {
		return err
	}
	return p.ProofFor(ctx, tx, v)
}

// Record 在原核查命令的同一事务完成核看、留证、逐人核实和关池，不接受预填证据号。
func (a NameOriginals) Record(ctx context.Context, tx *ent.Tx) error {
	q := a.Bind()
	if tx == nil || q.Command.Check.Proof != 0 || q.Command.Command <= 0 {
		return roles.ErrInvalid
	}
	t, err := q.lock(ctx, tx)
	if err != nil {
		return err
	}
	// 沿用本次取得的锁和核查来源，不另开资料事务。
	p, err := a.packet(ctx, tx)
	if err != nil {
		return err
	}
	id, err := p.Stamp(ctx, tx)
	if err != nil {
		return err
	}
	// 同一事务的后续失败由原命令整笔回滚。
	q.Command.Check.Proof = id
	return q.record(t)
}
