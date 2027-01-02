// 单件查阅只沿本工作已采用的资料版回到原单，不能借同人其他工作取件。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dailyOriginal 工作授权与单件归属共同绑定。
type dailyOriginal struct {
	file  per.Original  // 单件使用定位
	route per.ViewRoute // 本人原单
}

// photos 不返回单据密文引用、文件地址和用途键。
func (d pageDetail) photos() error {
	rows, err := d.photoRows()
	if err != nil {
		return err
	}
	rows, err = d.openPhotos(rows)
	if err != nil {
		return err
	}
	for _, row := range rows {
		f := row.file
		d.item.Photos = append(d.item.Photos, f.Category)
		d.item.PhotoTargets = append(d.item.PhotoTargets, &api.DailyPhoto{CaseId: fmt.Sprint(row.route.Case), AssetId: fmt.Sprint(f.ID), Edition: fmt.Sprint(f.Edition), Category: f.Category})
	}
	return nil
}

// openPhotos 满期或满期后仍有未结事项的原件不给入口。单件查看另按排他锁核对，不经此处。
func (d pageDetail) openPhotos(rows []dailyOriginal) ([]dailyOriginal, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.file.Secret)
	}
	open, err := d.vault.OpenOriginals(d.ctx, d.Tx, d.job.TenantID, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row dailyOriginal) bool { return !open[row.file.Secret] }), nil
}

// photoRows 一次查询本人当前有权且在本工作用途内的证卡资料版。
func (d pageDetail) photoRows() ([]dailyOriginal, error) {
	var fields []string
	if d.readable("identity.photo") {
		fields = append(fields, "ID")
	}
	if d.row.Request.Action == "handle" && d.readable("bank.photo") {
		fields = append(fields, "CARD")
	}
	if len(fields) == 0 {
		return nil, nil
	}
	return d.currentPhotos(fields)
}

// currentPhotos 用途未过期且仍是当前资料版的原件才能展示。
func (d pageDetail) currentPhotos(fields []string) ([]dailyOriginal, error) {
	j := d.job
	uses, err := d.Tx.HcmPerRetention.Query().Where(u.TenantID(j.TenantID), u.BookID(j.OriginBookID), u.CompanyKey(j.EmployerKey), u.EmploymentID(j.ID), u.ProfileIDNotNil(), u.State("OPEN"), u.ClosedAtIsNil(), u.FromAtLTE(d.Now), u.Or(u.UseUntilIsNil(), u.UseUntilGT(d.Now)), u.Or(u.DueAtIsNil(), u.DueAtGT(d.Now))).All(d.ctx)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, v := range uses {
		ids = append(ids, *v.ProfileID)
	}
	// 原工作用途不允许横跨其他人员或引用已替代的资料版。
	profiles, err := d.Tx.HcmPerProfile.Query().Where(p.TenantID(j.TenantID), p.IDIn(ids...), p.PersonID(j.PersonID), p.FieldCodeIn(fields...), p.RevisionIDNotNil(), p.ActiveUntilIsNil()).All(d.ctx)
	if err != nil {
		return nil, err
	}
	return d.photoDocs(profiles)
}

// photoDocs 原始资料修订须属于同一本账套及工作公司。
func (d pageDetail) photoDocs(profiles []*ent.HcmPerProfile) ([]dailyOriginal, error) {
	revs := map[int64][]string{}
	for _, v := range profiles {
		revs[*v.RevisionID] = append(revs[*v.RevisionID], v.FieldCode)
	}
	if len(revs) == 0 {
		return nil, nil
	}
	j := d.job
	docs, err := d.Tx.HcmPerDocket.Query().Where(c.TenantID(j.TenantID), c.BookID(j.OriginBookID), c.CompanyKey(j.EmployerKey), c.RevisionIDIn(slices.Collect(maps.Keys(revs))...)).All(d.ctx)
	if err != nil {
		return nil, err
	}
	candidates := map[int64]dailyOriginal{}
	// 只按原单当前槽位核明件版。
	for _, doc := range docs {
		for _, f := range dailyPictures(doc, revs[doc.RevisionID]) {
			route := per.ViewRoute{Tenant: j.TenantID, Book: j.OriginBookID, Case: doc.CaseID, Revision: doc.RevisionID, User: int64(d.Actor.UserID), Binding: d.binding, Purpose: "DETAIL"}
			candidates[f.Secret] = dailyOriginal{f, route}
		}
	}
	return d.availablePhotos(candidates)
}

// dailyPictures 从冻结的资料修订中只选获权的证件面及卡照。
func dailyPictures(doc *ent.HcmPerDocket, fields []string) []per.Original {
	var f data.FormContent
	if json.Unmarshal(doc.Form, &f) != nil {
		return nil
	}
	var out []per.Original
	if slices.Contains(fields, "ID") {
		for _, v := range f.Originals.Files {
			if per.IdentityCategory(v.Category) {
				out = append(out, v)
			}
		}
	}
	// 新版可能同时保留正反面，旧版只有一张卡照。
	if slices.Contains(fields, "CARD") {
		if len(f.Cards) > 0 {
			out = append(out, f.Cards...)
		} else if f.Card.ID > 0 {
			out = append(out, f.Card)
		}
	}
	return out
}

// availablePhotos 已清除、封闭或到期的原件不提供入口。
func (d pageDetail) availablePhotos(files map[int64]dailyOriginal) ([]dailyOriginal, error) {
	if len(files) == 0 {
		return nil, nil
	}
	tenant := d.job.TenantID
	ids, err := d.Tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(slices.Collect(maps.Keys(files))...), s.PurgedAtIsNil(), s.EraseState("OPEN"), s.EraseEpoch(0), s.Item("ASSET"), s.CipherNotNil()).IDs(d.ctx)
	if err != nil {
		return nil, err
	}
	uses, err := d.Tx.HcmPerRetention.Query().Where(u.TenantID(tenant), u.SecretIDIn(ids...), u.BookID(d.job.OriginBookID), u.State("OPEN"), u.ClosedAtIsNil(), u.FromAtLTE(d.Now), u.Or(u.UseUntilIsNil(), u.UseUntilGT(d.Now)), u.Or(u.DueAtIsNil(), u.DueAtGT(d.Now))).All(d.ctx)
	if err != nil {
		return nil, err
	}
	// 原件可用仍需与当前单据和图片用途一致。
	var allowed []int64
	for _, v := range uses {
		f := files[v.SecretID]
		if v.CaseID != nil && *v.CaseID == f.route.Case && v.ScopeKey == f.file.Scope {
			allowed = append(allowed, v.SecretID)
		}
	}
	return d.matchPhotos(files, allowed)
}

// matchPhotos 只展示原归单中的同一件、同一类别和同一版本。
func (d pageDetail) matchPhotos(files map[int64]dailyOriginal, ids []int64) ([]dailyOriginal, error) {
	rows, err := d.Tx.HcmPerAsset.Query().Where(a.TenantID(d.job.TenantID), a.SecretIDIn(ids...), a.SupersededAtIsNil(), a.FirstAtLT(d.day.AddDate(0, 0, 1))).Order(ent.Asc(a.FieldCategory, a.FieldID)).All(d.ctx)
	if err != nil {
		return nil, err
	}
	var out []dailyOriginal
	for _, v := range rows {
		f := files[v.SecretID]
		if f.file.ID == v.ID && v.Category == f.file.Category && f.file.Edition == v.Edition {
			out = append(out, f)
		}
	}
	return out, nil
}

// DailyPicture 只签出原行获准照片，原件仓储在每个传送阶段重新构造授权。
func (s SelfAccess) DailyPicture(ctx context.Context, in *api.DailyRosterRequest, store data.SecretRepo, q per.ViewRequest) (data.ViewRepo, per.ViewRequest, error) {
	store.Session = s.personnelActor()
	access := dailyAccess{s, in, store}
	row, err := rosterWork(ctx, s, false, func(x *rosterSession) (*dailyOriginal, error) { return access.openPicture(x, q) })
	if err != nil {
		return data.ViewRepo{}, q, err
	}
	q.Route = row.route
	repo := data.ViewRepo{Store: store, Revision: access.revision, Authorize: access.grant}
	return repo, q, nil
}

// dailyAccess 每次查阅只持有本次登录和原查询，不保存原文。
type dailyAccess struct {
	self  SelfAccess              // 认证会话
	in    *api.DailyRosterRequest // 原始查询
	store data.SecretRepo         // 企业资料仓储
}

// openPicture 取件前先用名册同一份判定核一次，过了清除日直接拒绝。取件事务另按排他锁再核，两步不同事务，不会互等。
func (a dailyAccess) openPicture(x *rosterSession, q per.ViewRequest) (*dailyOriginal, error) {
	row, err := a.picture(x, q)
	if err != nil {
		return nil, err
	}
	id := row.file.Secret
	open, err := a.store.OpenOriginals(x.ctx, x.Tx, row.route.Tenant, []int64{id})
	if err != nil {
		return nil, err
	}
	// 旧入口和没有权限一样处理，不说成服务故障。
	if !open[id] {
		return nil, roles.ErrForbidden
	}
	return row, nil
}

// picture 原单和件版同时一致才允许取件。
func (a dailyAccess) picture(x *rosterSession, q per.ViewRequest) (*dailyOriginal, error) {
	d, err := x.selectedPage(a.self, a.in, a.store)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	rows, err := d.photoRows()
	if err != nil {
		return nil, err
	}
	for _, v := range rows {
		if v.file.ID == q.Asset && v.file.Edition == q.Edition && q.Route.Case == v.route.Case {
			return &v, nil
		}
	}
	return nil, roles.ErrForbidden
}

// revision 同一事务内复核选账、绑定、行键、原件和查阅权限。
func (a dailyAccess) revision(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (per.OriginalSet, error) {
	snap, err := materialSnapshot(ctx, tx, q.Route.Tenant)
	if err != nil {
		return per.OriginalSet{}, err
	}
	w := &workSession{ctx: ctx, subject: a.self.User, Editor: roles.Editor{Tx: tx, Actor: a.self.personnelActor(), AccountSnapshot: snap}}
	x := &rosterSession{workSession: w, rows: map[string]*rosterLine{}, stores: map[string]bool{}}
	row, err := a.picture(x, q)
	if err != nil || row.route != q.Route {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	return per.OriginalSet{Files: []per.Original{row.file}}, nil
}

// grant 授权摘要绑定前一步刚重验的快照、工作和登录身份。
func (a dailyAccess) grant(_ context.Context, _ *ent.Tx, r per.ViewRoute, set per.OriginalSet) (per.ViewGrant, error) {
	actor := a.self.personnelActor()
	scope := orgDigest(a.in.Snapshot, a.in.Key, r, set)
	return per.ViewGrant{Route: r, Member: int64(actor.MembershipID), Qualification: int64(actor.Epoch), Allowed: r.Purpose == "DETAIL", Source: a.in.Key, Scope: scope}, nil
}
