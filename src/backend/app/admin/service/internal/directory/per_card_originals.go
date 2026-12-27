// 换卡核看复用 0019 授准与 0021 逐件回执，只把用途扩到本代卡侧来源。
package directory

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardView 换卡核看所需的待核行、本代来源和原件定位。
type CardView struct {
	Tenant     int64           // 企业
	Book       int64           // 账套
	Case       int64           // 原单
	Revision   int64           // 本次修订
	Review     int64           // 待核行
	Generation int32           // 本次代次
	Pool       int64           // 本代来源行
	Member     int64           // 实际成员
	Binding    int64           // 绑定
	Actor      string          // 自然人
	OwnerEpoch int64           // 归属代次
	Photo      int64           // 原照
	Edition    int64           // 原照版本
	Store      data.SecretRepo // 资料仓储
}

// LoadCardView 只读本代仍待核的卡侧来源，缺来源或非本人一律拒绝。
func LoadCardView(ctx context.Context, db *ent.Client, store data.SecretRepo, o data.EntryOperator, review int64) (CardView, error) {
	row, err := db.HcmPerReview.Query().Where(r.ID(review), r.Kind("CARD"), r.State("PENDING"),
		r.TenantID(int64(o.Actor.TenantID)), r.BookID(o.Actor.BookID)).Only(ctx)
	if err != nil {
		return CardView{}, roles.ErrForbidden
	}
	docket, err := db.HcmPerDocket.Query().Where(d.RevisionID(row.RevisionID), d.Kind("CARD")).Only(ctx)
	if err != nil {
		return CardView{}, roles.ErrForbidden
	}
	// 来源行必须属于当前登录人并且仍开放。
	pool, err := db.HcmPerTaskPool.Query().Where(p.ReviewID(row.ID), p.Generation(row.Generation),
		p.MemberID(int64(o.Actor.MembershipID)), p.BindingID(o.Binding), p.ActorKey(o.Person), p.ClosedAtIsNil()).Only(ctx)
	if err != nil {
		return CardView{}, roles.ErrForbidden
	}
	photo, edition, err := cardPhotoRef(db, row.RevisionID)
	if err != nil {
		return CardView{}, err
	}
	return CardView{Tenant: row.TenantID, Book: row.BookID, Case: docket.CaseID, Revision: row.RevisionID, Review: row.ID,
		Generation: row.Generation, Pool: pool.ID, Member: int64(o.Actor.MembershipID), Binding: o.Binding, Actor: o.Person,
		OwnerEpoch: docket.OwnerEpoch, Photo: photo, Edition: edition, Store: store}, nil
}

// cardPhotoRef 修订正文只带原件号和版本，不复制卡面内容。
func cardPhotoRef(db *ent.Client, revision int64) (int64, int64, error) {
	ctx := context.Background()
	row, err := db.HcmRevision.Query().Where(rv.ID(revision)).Only(ctx)
	if err != nil {
		return 0, 0, roles.ErrNotFound
	}
	var body struct {
		Photo   int64 `json:"photo"`
		Edition int64 `json:"edition"`
	}
	if err = json.Unmarshal(row.Payload, &body); err != nil || body.Photo <= 0 || body.Edition <= 0 {
		return 0, 0, roles.ErrNotFound
	}
	return body.Photo, body.Edition, nil
}

// Route 用途固定为 CARD，只认本代来源行。
func (v CardView) Route() per.ViewRoute {
	return per.ViewRoute{Tenant: v.Tenant, Book: v.Book, Case: v.Case, Revision: v.Revision, User: v.Member,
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
	if q.Route != v.Route() || v.Photo <= 0 || v.Edition <= 0 {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	row, err := tx.Client().HcmPerAsset.Query().Where(a.ID(v.Photo), a.TenantID(v.Tenant), a.SupersededAtIsNil()).Only(ctx)
	if err != nil || row.Edition != v.Edition {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	return per.OriginalSet{Files: []per.Original{{ID: row.ID, Edition: row.Edition, Secret: row.SecretID, Category: "BANK_CARD"}}}, nil
}

// authorize 只给当前来源行一个用途，范围摘要取入池时冻结的依据。
func (v CardView) authorize(ctx context.Context, tx *ent.Tx, route per.ViewRoute, _ per.OriginalSet) (per.ViewGrant, error) {
	row, err := tx.Client().HcmPerTaskPool.Query().Where(p.ID(v.Pool), p.ReviewID(v.Review), p.Generation(v.Generation),
		p.MemberID(v.Member), p.BindingID(v.Binding), p.ActorKey(v.Actor), p.ClosedAtIsNil()).Only(ctx)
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
