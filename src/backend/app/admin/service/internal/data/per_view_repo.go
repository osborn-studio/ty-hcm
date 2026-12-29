// 原件读取与核看共用 0019 的授准和验读，只读取 0020 已挂接的单人原件。
package data

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// ErrViewProof 查看凭据与本件当前授权不符，调用方按状态变化处理而非依赖故障。
var ErrViewProof = errors.New("查看凭据已失效")

// ViewRepo 所有回调使用传入的事务。缺失的职责适配不得退回普通查看。
// Revision 只复核已锁的修订。后续授权及用途复核不能反向补锁。
type ViewRepo struct {
	Store     SecretRepo                                                                            // 同企业资料库
	Revision  func(context.Context, *ent.Tx, per.ViewRequest) (per.OriginalSet, error)              // 0014 锁定原单、修订、经办链和步骤
	Authorize func(context.Context, *ent.Tx, per.ViewRoute, per.OriginalSet) (per.ViewGrant, error) // 0012 实时重验登录、动作和整套字段范围
	Pool      func(context.Context, *ent.Tx, per.ViewGrant) error                                   // 0015 当前步骤、代次、池行、双方资格与自然人回避
	Verify    func(context.Context, *ent.Tx, per.ViewGrant) error                                   // 0036 当前核验职责
}

// viewFrame 本次锁内核对的资料集合，每次交付、回执和同意均重新构建。
type viewFrame struct {
	roster  *nameRosterView // 仅启用名单无件时绑定核证资料
	*ent.Tx                 // 不跨事务复用
	grant   per.ViewGrant   // 当前单一来源
	set     per.OriginalSet // 原件集合
	pieces  []viewPiece     // 有序原件与用途
	scope   string          // 授权摘要
	digest  string          // 必看件或候选集合摘要
	until   time.Time       // 本次最早失效时刻
}

// current 只由调用者已建立的事务进入。同意时不得另开事务复核。
func (r ViewRepo) current(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (*viewFrame, error) {
	route := q.Route
	if tx == nil || r.Store.Keys == nil || route.Tenant != r.Store.Keys.tenant || !route.Valid() || r.Revision == nil || r.Authorize == nil {
		return nil, errSecret
	}
	// 客户端点开某一面不能缩减审批所需的整套清单。
	if route.Purpose == "APPROVAL" {
		q = per.ViewRequest{Route: route}
	}
	set, err := r.Revision(ctx, tx, q)
	if err != nil || !set.Valid(route.Purpose) {
		return nil, errSecret
	}
	return r.authorized(ctx, tx, route, set)
}

// authorized 来源通过后按附件顺序加锁，核准全部用途及最早截止。
func (r ViewRepo) authorized(ctx context.Context, tx *ent.Tx, route per.ViewRoute, set per.OriginalSet) (*viewFrame, error) {
	f, err := r.granted(ctx, tx, route, set)
	if err != nil {
		return nil, err
	}
	if err = f.load(ctx, r.Store.Uses); err != nil || !f.live(ctx) {
		return nil, errSecret
	}
	f.guardCommit()
	return f, nil
}

// granted 有件与无件核对共用同一授权、当前池行和资格复验。
func (r ViewRepo) granted(ctx context.Context, tx *ent.Tx, route per.ViewRoute, set per.OriginalSet) (*viewFrame, error) {
	grant, err := r.Authorize(ctx, tx, route, set)
	if err != nil || !grant.Valid(route) || !r.eligible(ctx, tx, grant) {
		return nil, errSecret
	}
	// 同一绝对时间由不同进程读取时不受本机时区影响。
	grant.Until = grant.Until.UTC()
	f := &viewFrame{Tx: tx, grant: grant, set: set, until: grant.Until}
	return f, nil
}

// guardCommit 授准、回执及外层同意事务均在实际提交前再检查最早截止。
func (f *viewFrame) guardCommit() {
	f.OnCommit(func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			if !f.live(ctx) {
				return errSecret
			}
			return next.Commit(ctx, tx)
		})
	})
}

// eligible 不以经办、普通资料查看或现场查验替代审批资格。
func (r ViewRepo) eligible(ctx context.Context, tx *ent.Tx, g per.ViewGrant) bool {
	switch g.Route.Purpose {
	case "APPROVAL", "NAME", "CARD":
		return r.Pool != nil && r.Pool(ctx, tx, g) == nil
	case "VERIFY", "SELF":
		return r.Verify != nil && r.Verify(ctx, tx, g) == nil
	case "OWNER", "DETAIL", "PREVIEW":
		return true
	}
	return false
}

// live 事务提交后及交付前均按绝对时刻复核。
func (f *viewFrame) live(ctx context.Context) bool {
	return ctx.Err() == nil && (f.until.IsZero() || time.Now().UTC().Before(f.until))
}

// begin 仅处理一件原件，异常时回滚尚未交给调用者的事务。
func (r ViewRepo) begin(ctx context.Context, q per.ViewRequest) (frame *viewFrame, piece *viewPiece, err error) {
	// HTTP 入口没有会话视图，受控回调前统一放入系统视图，禁止游离查询。
	ctx = viewer.NewSystemViewerContext(ctx)
	if r.Store.DB == nil || q.Asset <= 0 || q.Edition <= 0 || perlog.Trace(ctx) == "" {
		return nil, nil, errSecret
	}
	// 平台事务建立失败按依赖故障返回，不纳管业务错误。
	tx, err := r.Store.DB.Tx(ctx)
	if err != nil {
		return nil, nil, errSecretFault
	}
	defer cleanupViewTx(tx, &piece)
	// 核看不得在获得企业及原单锁之前解析当前授权。
	if err = r.Store.lockRequest(ctx, tx, viewTarget(q.Route)); err != nil {
		return nil, nil, errSecret
	}
	// 只在成功匹配具体件版后把事务交给传送方。
	frame, err = r.current(ctx, tx, q)
	if err != nil {
		return nil, nil, err
	}
	return frame.find(q)
}

// cleanupViewTx 未取得具体件版时回滚事务，取得后由调用方管理。
func cleanupViewTx(tx *ent.Tx, piece **viewPiece) {
	if *piece == nil {
		cleanup.Finish(tx.Rollback)
	}
}

// find 按原件和版本同时定位，不能只比较上传槽位。
func (frame *viewFrame) find(q per.ViewRequest) (*viewFrame, *viewPiece, error) {
	for i := range frame.pieces {
		p := &frame.pieces[i]
		if p.file.ID == q.Asset && p.file.Edition == q.Edition {
			return frame, p, nil
		}
	}
	return nil, nil, errSecret
}

// Start 当前授准先提交，再验读待交付的密文并校验实际文件结构。
func (r ViewRepo) Start(ctx context.Context, q per.ViewRequest) (per.ViewContent, error) {
	f, p, err := r.begin(ctx, q)
	if err != nil {
		return per.ViewContent{}, err
	}
	defer cleanup.Finish(f.Rollback)
	row, err := p.ref.lock(ctx, f.Tx)
	if err != nil || !f.live(ctx) {
		return per.ViewContent{}, errSecret
	}
	// 先提交本次唯一的授准，后续每个阶段都引用同一键。
	ticket := per.ViewTicket{Request: q, ReadKey: rand.Text()}
	if f.append(ctx, p, ticket.ReadKey, "GRANTED") != nil || f.Commit() != nil {
		return per.ViewContent{}, errSecretFault
	}
	p.row = row
	return r.openContent(ctx, f, p, ticket)
}

// openContent 复用原密封工具核验随机密文和已登记版本，不复用旧链接中的文件名或位置。
func (r ViewRepo) openContent(ctx context.Context, f *viewFrame, p *viewPiece, ticket per.ViewTicket) (per.ViewContent, error) {
	raw, err := r.Store.Keys.verify(p.row)
	if err != nil || !p.valid(raw) || !f.live(ctx) {
		clear(raw)
		if r.Failed(ctx, ticket) != nil {
			return per.ViewContent{}, errSecretFault
		}
		return per.ViewContent{}, errSecret
	}
	// 扩展名来自归单登记，正文已按该扩展名验真。
	return per.ViewContent{Ticket: ticket, Bytes: raw, Extension: p.version.Extension}, nil
}

// RequireViewed 只证明本次审批步骤具备全部原件回执，不代替审批决定或核验结论。
func (r ViewRepo) RequireViewed(ctx context.Context, tx *ent.Tx, route per.ViewRoute) error {
	// 核对用途只在本代来源仍开放时成立，其余用途仍在入口拒绝。
	if route.Purpose != "APPROVAL" && route.Purpose != "CARD" {
		return flow.ErrIncomplete
	}
	f, err := r.current(ctx, tx, per.ViewRequest{Route: route})
	if err != nil {
		return viewProofError(err)
	}
	// 日志仓储故障不能归为核看不全，也不能使用缓存的旧凭据。
	seen, err := f.history(ctx, "")
	if err != nil {
		return viewProofError(err)
	}
	if !f.live(ctx) || f.complete(seen) != nil {
		return flow.ErrIncomplete
	}
	return nil
}

// viewProofError 只有明确拒绝核验才转成缺少本次凭据，保留依赖故障。
func viewProofError(err error) error {
	if err == errSecret {
		return flow.ErrIncomplete
	}
	return err
}

// CardShown 只为换卡核对用途闭合展示环节，普通预览或审批记录均不可替代。
func (r ViewRepo) CardShown(ctx context.Context, t per.ViewTicket) error {
	if t.Request.Route.Purpose != "CARD" {
		return roles.ErrForbidden
	}
	_, err := r.transition(ctx, t, "VIEWED")
	return err
}
