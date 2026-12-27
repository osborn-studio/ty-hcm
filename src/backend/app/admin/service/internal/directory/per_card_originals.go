// 换卡核看复用 0019 授准与 0021 逐件回执，只把用途扩到本代卡侧来源。
package directory

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardViewQuery 只按当前登录、企业和待核行定位本代换卡原件。
type CardViewQuery struct {
	Operator data.EntryOperator // 当前登录与绑定
	Review   int64              // 待核申请
}

// CardView 换卡核看所需的待核行、本代来源和原件定位。
type CardView struct {
	Tenant     int64           // 企业
	Book       int64           // 账套
	Case       int64           // 原照所属原单
	Revision   int64           // 本次换卡修订
	ViewRev    int64           // 原照原单有效修订
	User       int64           // 登录账号
	Person     int64           // 永久档案
	Review     int64           // 待核行
	Generation int32           // 本次代次
	Pool       int64           // 本代来源行
	Source     string          // 当前授权来源
	Member     int64           // 实际成员
	Binding    int64           // 绑定
	Actor      string          // 自然人
	OwnerEpoch int64           // 归属代次
	Photo      int64           // 原照
	Edition    int64           // 原照版本
	Secret     int64           // 原件密文
	UID        string          // 密文不变编号
	Scope      string          // 原件用途
	Store      data.SecretRepo // 资料仓储
}

// cardPhotoQuery 原件解析只取本代修订和所属企业账套。
type cardPhotoQuery struct {
	tenant   int64 // 企业
	book     int64 // 账套
	revision int64 // 换卡修订
}

// cardPhotoInfo 原件在视图中的定位与版本。
type cardPhotoInfo struct {
	assetID int64  // 原件
	edition int64  // 版本
	secret  int64  // 密文
	caseID  int64  // 原单
	viewRev int64  // 原单有效修订
	uid     string // 密文不变编号
	scope   string // 原件用途
}

// cardViewParts 装配视图所需的已锁定对象，避免长参数列表。
type cardViewParts struct {
	operator data.EntryOperator  // 登录与绑定
	row      *ent.HcmPerReview   // 待核行
	pool     *ent.HcmPerTaskPool // 当前来源
	docket   *ent.HcmPerDocket   // 换卡原单
	photo    cardPhotoInfo       // 原件定位
}

// LoadCardView 只读本代仍待核的卡侧来源，缺来源或非本人一律拒绝。
func LoadCardView(ctx context.Context, db *ent.Client, store data.SecretRepo, q CardViewQuery) (CardView, error) {
	if !q.valid(db) {
		return CardView{}, roles.ErrForbidden
	}
	o := q.Operator
	row, err := cardReviewRow(ctx, db, o, q.Review)
	if err != nil {
		return CardView{}, err
	}
	// 来源行必须属于当前登录人并且仍开放。
	pool, err := cardPool(ctx, db, row, o)
	if err != nil {
		return CardView{}, err
	}
	// 换卡原单和原照都必须落到真实人员及版本。
	docket, photo, err := cardViewSource(ctx, db, row)
	if err != nil {
		return CardView{}, err
	}
	parts := cardViewParts{operator: o, row: row, pool: pool, docket: docket, photo: photo}
	return parts.view(store), nil
}

// valid 核看定位必须齐备，缺少任一可信字段不得读取原照。
func (q CardViewQuery) valid(db *ent.Client) bool {
	return db != nil && q.Review > 0 && q.Operator.Binding > 0 && q.Operator.Person != ""
}

// cardViewSource 核看待核行的换卡原单有效人员与原照元数据。
func cardViewSource(ctx context.Context, db *ent.Client, row *ent.HcmPerReview) (*ent.HcmPerDocket, cardPhotoInfo, error) {
	docket, err := db.HcmPerDocket.Query().Where(d.RevisionID(row.RevisionID), d.Kind("CARD")).Only(ctx)
	if err != nil || docket.PersonID == nil {
		return nil, cardPhotoInfo{}, roles.ErrForbidden
	}
	query := cardPhotoQuery{tenant: row.TenantID, book: row.BookID, revision: row.RevisionID}
	photo, err := cardPhotoOriginal(ctx, db, query)
	if err != nil {
		return nil, cardPhotoInfo{}, err
	}
	return docket, photo, nil
}

// cardReviewRow 待核行必须属于当前企业与账套且仍在待核。
func cardReviewRow(ctx context.Context, db *ent.Client, o data.EntryOperator, review int64) (*ent.HcmPerReview, error) {
	row, err := db.HcmPerReview.Query().Where(r.ID(review), r.Kind("CARD"), r.State("PENDING"),
		r.TenantID(int64(o.Actor.TenantID)), r.BookID(o.Actor.BookID)).Only(ctx)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	return row, nil
}

// cardPool 当前登录人只能读取自己的本代来源行。
func cardPool(ctx context.Context, db *ent.Client, row *ent.HcmPerReview, o data.EntryOperator) (*ent.HcmPerTaskPool, error) {
	pool, err := db.HcmPerTaskPool.Query().Where(p.ReviewID(row.ID), p.Generation(row.Generation),
		p.MemberID(int64(o.Actor.MembershipID)), p.BindingID(o.Binding), p.ActorKey(o.Person), p.ClosedAtIsNil()).Only(ctx)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	return pool, nil
}

// view 只组装视图字段，不复制卡号或原因正文。
func (p cardViewParts) view(store data.SecretRepo) CardView {
	o, row, photo := p.operator, p.row, p.photo
	return CardView{Tenant: row.TenantID, Book: row.BookID, Case: photo.caseID, Revision: row.RevisionID, ViewRev: photo.viewRev,
		User: int64(o.Actor.UserID), Person: *p.docket.PersonID, Review: row.ID, Generation: row.Generation, Pool: p.pool.ID, Source: p.pool.SourceKey,
		Member: int64(o.Actor.MembershipID), Binding: o.Binding, Actor: o.Person, OwnerEpoch: p.docket.OwnerEpoch,
		Photo: photo.assetID, Edition: photo.edition, Secret: photo.secret, UID: photo.uid, Scope: photo.scope, Store: store}
}

// cardPhotoRef 修订正文只带原件号和版本，不复制卡面内容。
func cardPhotoRef(db *ent.Client, revision int64) (int64, int64, error) {
	row, err := db.HcmRevision.Query().Where(rv.ID(revision)).Only(context.Background())
	if err != nil {
		return 0, 0, roles.ErrNotFound
	}
	var body struct {
		Photo   int64 `json:"photo"`   // 本人原件
		Edition int64 `json:"edition"` // 原件版本
	}
	if err = json.Unmarshal(row.Payload, &body); err != nil || body.Photo <= 0 || body.Edition <= 0 {
		return 0, 0, roles.ErrNotFound
	}
	return body.Photo, body.Edition, nil
}

// cardPhotoOriginal 原件、密文和当前用途必须指向同一原单与人员。
func cardPhotoOriginal(ctx context.Context, db *ent.Client, q cardPhotoQuery) (cardPhotoInfo, error) {
	photo, edition, err := cardPhotoRef(db, q.revision)
	if err != nil {
		return cardPhotoInfo{}, err
	}
	// 原件必须是本企业仍在用的整卡照片及冻结版本。
	asset, err := cardAsset(ctx, db, cardAssetQuery{tenant: q.tenant, photo: photo, edition: edition})
	if err != nil {
		return cardPhotoInfo{}, err
	}
	return cardAssetUse(ctx, db, q, asset)
}

// cardAssetQuery 本次原件核对的版本定位。
type cardAssetQuery struct {
	tenant  int64 // 企业
	photo   int64 // 原件
	edition int64 // 版本
}

// cardAsset 只接受本企业仍在用的整卡原件及冻结版本。
func cardAsset(ctx context.Context, db *ent.Client, q cardAssetQuery) (*ent.HcmPerAsset, error) {
	asset, err := db.HcmPerAsset.Query().Where(a.ID(q.photo), a.TenantID(q.tenant), a.Category("BANK_CARD"), a.SupersededAtIsNil()).Only(ctx)
	if err != nil || asset.Edition != q.edition {
		return nil, roles.ErrForbidden
	}
	return asset, nil
}

// cardAssetUse 密文和当前用途必须指向同一原单，缺失即拒绝核看。
func cardAssetUse(ctx context.Context, db *ent.Client, q cardPhotoQuery, asset *ent.HcmPerAsset) (cardPhotoInfo, error) {
	// 密文必须是本企业已开放的原件载体。
	secret, err := db.HcmPerSecret.Query().Where(sc.ID(asset.SecretID), sc.TenantID(q.tenant), sc.Item("ASSET"),
		sc.EraseState("OPEN"), sc.CipherNotNil(), sc.PurgedAtIsNil(), sc.ObjectKeyIsNil()).Only(ctx)
	if err != nil {
		return cardPhotoInfo{}, roles.ErrForbidden
	}
	// 当前用途必须与密文同属一份原单。
	use, err := cardRetention(ctx, db, q, secret.ID)
	if err != nil || secret.CaseID == nil || *secret.CaseID != *use.CaseID {
		return cardPhotoInfo{}, roles.ErrForbidden
	}
	// 核看记录使用原单下真实存在的修订。
	viewRev, err := cardSourceRevision(ctx, db, q, *use.CaseID)
	if err != nil {
		return cardPhotoInfo{}, err
	}
	return cardPhotoInfo{assetID: asset.ID, edition: asset.Edition, secret: secret.ID, caseID: *use.CaseID,
		viewRev: viewRev, uid: secret.UID, scope: use.ScopeKey}, nil
}

// cardSourceRevision 核看记录只引用原照原单下真实存在的修订。
func cardSourceRevision(ctx context.Context, db *ent.Client, q cardPhotoQuery, caseID int64) (int64, error) {
	row, err := db.HcmRevision.Query().Where(rv.TenantID(q.tenant), rv.BookID(q.book), rv.CaseID(caseID)).Order(ent.Desc(rv.FieldID)).First(ctx)
	if err != nil {
		return 0, roles.ErrForbidden
	}
	return row.ID, nil
}

// cardRetention 取本账套仍开放且绑定原单的当前用途。
func cardRetention(ctx context.Context, db *ent.Client, q cardPhotoQuery, secret int64) (*ent.HcmPerRetention, error) {
	use, err := db.HcmPerRetention.Query().Where(u.SecretID(secret), u.TenantID(q.tenant), u.BookID(q.book),
		u.State("OPEN"), u.ClosedAtIsNil(), u.CaseIDNotNil(), u.ScopeKeyNEQ("")).Order(u.ByID()).First(ctx)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	return use, nil
}

// Route 用途固定为 CARD，只认本代来源行。
func (v CardView) Route() per.ViewRoute {
	return per.ViewRoute{Tenant: v.Tenant, Book: v.Book, Case: v.Case, Revision: v.ViewRev, User: v.User,
		Binding: v.Binding, Purpose: "CARD", Review: v.Review, Generation: v.Generation, Pool: v.Pool, OwnerEpoch: v.OwnerEpoch}
}

// Repo 复用 0019 的授准、逐块复权和 0021 的逐件回执。
func (v CardView) Repo() data.ViewRepo {
	return data.ViewRepo{Store: v.Store, Revision: v.revision, Pool: v.pool, Authorize: v.authorize}
}

// RequireViewed 只在同一事务内确认本人已看过本修订的原照。
func (v CardView) RequireViewed(ctx context.Context, tx *ent.Tx) error {
	return v.Repo().RequireViewed(ctx, tx, v.Route())
}

// revision 修订、原单和原件版本必须与待核行一致。
func (v CardView) revision(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (per.OriginalSet, error) {
	if q.Route != v.Route() || v.Photo <= 0 || v.Edition <= 0 || v.UID == "" || v.Scope == "" {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	if q.Asset != 0 && (q.Asset != v.Photo || q.Edition != v.Edition) {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	// 每次传送仍重核原件行，不能沿用加载时的版本。
	row, err := tx.Client().HcmPerAsset.Query().Where(a.ID(v.Photo), a.TenantID(v.Tenant), a.Category("BANK_CARD"),
		a.SupersededAtIsNil()).Only(ctx)
	if err != nil || row.Edition != v.Edition || row.SecretID != v.Secret {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	return per.OriginalSet{Files: []per.Original{{ID: v.Photo, Edition: v.Edition, Secret: v.Secret, UID: v.UID,
		Category: "BANK_CARD", Scope: v.Scope}}}, nil
}

// authorize 只给当前来源行一个用途，范围摘要取入池时冻结的依据。
func (v CardView) authorize(ctx context.Context, tx *ent.Tx, route per.ViewRoute, _ per.OriginalSet) (per.ViewGrant, error) {
	row, err := tx.Client().HcmPerTaskPool.Query().Where(p.ID(v.Pool), p.TenantID(v.Tenant), p.BookID(v.Book),
		p.ReviewID(v.Review), p.Generation(v.Generation), p.MemberID(v.Member), p.BindingID(v.Binding), p.ActorKey(v.Actor),
		p.ClosedAtIsNil()).Only(ctx)
	if err != nil {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	return per.ViewGrant{Route: route, Member: v.Member, Qualification: row.Version, Source: row.SourceKey,
		Scope: row.BasisDigest, Allowed: true}, nil
}

// pool 来源行和本代待核行都必须仍然开放。
func (v CardView) pool(ctx context.Context, tx *ent.Tx, g per.ViewGrant) error {
	ok, err := tx.Client().HcmPerReview.Query().Where(r.ID(v.Review), r.Kind("CARD"), r.State("PENDING"),
		r.Generation(v.Generation)).Exist(ctx)
	if err != nil || !ok || g.Member != v.Member {
		return roles.ErrForbidden
	}
	return nil
}
