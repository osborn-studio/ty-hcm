// 核对案材料在归单、展示、核准三个时点分别重验当前修订与双方资格。
package directory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// UploadOldStaff 预定位已登记的核对案，分块与归单仍分别在资料事务中复核。
func (a OldStaffAccess) UploadOldStaff(ctx context.Context, q *api.OldStaffUpload) (*api.OldStaffReply, error) {
	x, err := oldStaffWork(ctx, a, func(s *oldStaffSession) (*oldStaffCase, error) {
		return s.current(q.RevisionId, q.ExpectedVersion, true)
	})
	if err != nil {
		return nil, err
	}
	if x.doc.Stage != "DRAFT" {
		return nil, ErrOldStaffChanged
	}
	return x.upload(viewer.NewSystemViewerContext(ctx), q)
}

// plan 证明类别、版号和来源命令不可由客户端改写。
func (x *oldStaffCase) plan() data.UploadPlan {
	f, d := x.form, x.doc
	return data.UploadPlan{Case: d.CaseID, Tenant: d.TenantID, Book: d.BookID, Member: d.OwnerMember, Binding: d.OwnerBindingID,
		Actor: f.Maker, Command: f.Command, Target: fmt.Sprintf("old-staff/%d", d.RevisionID), Category: "PROOF", Sequence: 1, Edition: d.OwnerEpoch,
		Extension: f.Extension, Size: f.Size, Digest: f.Digest}
}

// upload 仅以资料仓储实际提交结果返回版本。
func (x *oldStaffCase) upload(ctx context.Context, q *api.OldStaffUpload) (*api.OldStaffReply, error) {
	repo := data.UploadRepo{Store: x.Materials, Guard: x.guard}
	plan := x.plan()
	reply := x.reply()
	var err error
	switch q.Phase {
	case "BEGIN":
		_, err = repo.Begin(ctx, plan)
	case "PART":
		_, err = repo.Receive(ctx, data.UploadPart{Plan: plan, Ordinal: q.Ordinal, Size: int64(len(q.Content)), Digest: q.PartDigest, Content: bytes.NewReader(q.Content)})
	// 归单时才绑定证明并更新待核版本。
	case "ATTACH":
		_, err = repo.Attach(ctx, plan, data.Adoption{Use: x.use(data.OldStaffProof), Bind: x.attach})
		reply = x.reply()
	default:
		return nil, roles.ErrInvalid
	}
	return reply, err
}

// refresh 分块和查阅走仓储自有企业锁，回调仅重建资格，不另开事务。
func (x *oldStaffCase) refresh(ctx context.Context, tx *ent.Tx, mine bool) error {
	s, err := x.session(ctx, tx)
	if err != nil {
		return err
	}
	v, err := s.current(fmt.Sprint(x.doc.RevisionID), fmt.Sprint(x.doc.Version), mine)
	if err != nil {
		return err
	}
	if v.doc.BasisDigest != x.doc.BasisDigest || v.me.BindingID != x.me.BindingID {
		return ErrOldStaffChanged
	}
	v.work = x.work
	*x = *v
	return nil
}

// guard 只允许本次原人对本版上传一份原册。
func (x *oldStaffCase) guard(ctx context.Context, tx *ent.Tx, p data.UploadPlan) error {
	if err := x.refresh(ctx, tx, true); err != nil {
		return err
	}
	if x.doc.Stage != "DRAFT" || p != x.plan() {
		return ErrOldStaffChanged
	}
	return nil
}

// attach 合件校验完成才冻结原件定位并写入待核，禁止仅凭声明摘要提交。
func (x *oldStaffCase) attach(ctx context.Context, tx *ent.Tx, a data.UploadedAsset) error {
	x.form.RevisionVersion++
	x.form.File = per.Original{ID: a.ID, Edition: a.Edition, Category: a.Category, Scope: data.OldStaffProof, Secret: a.Ref.ID, UID: a.Ref.UID}
	raw, err := json.Marshal(x.form)
	if err != nil {
		return err
	}
	if err = tx.HcmRevision.UpdateOneID(x.doc.RevisionID).SetPayload(raw).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	x.doc, err = tx.HcmPerDocket.UpdateOne(x.doc).Where(d.Version(x.doc.Version), d.Stage("DRAFT")).SetForm(raw).
		SetStage("PENDING").SetBasisDigest(x.digest()).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	// 原号核对对象由完整修订和原件确定。
	row := x.doc
	return tx.HcmPerReview.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).
		SetKind("OLD_STAFF").SetObjectKey(row.BasisDigest).SetSourceKey(row.CompanyKey).SetGeneration(1).SetState("PENDING").
		SetMemberID(row.OwnerMember).SetBindingID(row.OwnerBindingID).SetActorKey(x.form.Maker).SetCommandID(x.form.Command).
		SetReasonRef(x.form.Note).SetBasisDigest(row.BasisDigest).Exec(ctx)
}

// OldStaffRead 查阅只能使用当前会话重建的核验原件仓储。
type OldStaffRead struct {
	Repo    data.ViewRepo      // 统一传输及回执
	Request per.ViewRequest    // 仅本版原件
	Reply   *api.OldStaffReply // 受控说明
}

// OldStaffView 查看和展示确认各自核对权限。
func (a OldStaffAccess) OldStaffView(ctx context.Context, q *api.OldStaffView) (*OldStaffRead, error) {
	return oldStaffWork(ctx, a, func(s *oldStaffSession) (*OldStaffRead, error) {
		x, err := s.current(q.RevisionId, q.ExpectedVersion, false)
		if err != nil {
			return nil, err
		}
		if x.doc.Stage != "PENDING" {
			return nil, ErrOldStaffChanged
		}
		// 展示回执无需再次读取核实说明。
		v := x.view()
		if q.ReadKey == "" {
			route := v.Request.Route
			note := data.SecretRead{Ref: data.SecretRef{ID: x.form.Note, Tenant: route.Tenant}, Book: route.Book, Scope: data.OldStaffNote, User: route.User, Binding: route.Binding, Purpose: "DETAIL"}
			v.Reply.Note, err = s.Materials.OldStaffReason(s.ctx, s.tx, note, x.use(note.Scope))
		}
		return v, err
	})
}

// view 限定 VERIFY 的单件用途，不能借审批任务或资料更正查看。
func (x *oldStaffCase) view() *OldStaffRead {
	r := per.ViewRoute{Tenant: x.doc.TenantID, Book: x.doc.BookID, User: int64(x.me.UserID), Binding: x.me.BindingID,
		Case: x.doc.CaseID, Revision: x.doc.RevisionID, OwnerEpoch: x.doc.OwnerEpoch, Purpose: "VERIFY"}
	req := per.ViewRequest{Route: r, Asset: x.form.File.ID, Edition: x.form.File.Edition}
	repo := data.ViewRepo{Store: x.Materials, Revision: x.original, Authorize: x.authorize, Verify: x.verifyGrant}
	return &OldStaffRead{Repo: repo, Request: req, Reply: x.reply()}
}

// original 所有传输阶段都重验当前修订、证明和查看人。
func (x *oldStaffCase) original(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (per.OriginalSet, error) {
	if err := x.refresh(ctx, tx, false); err != nil {
		return per.OriginalSet{}, err
	}
	if x.doc.Stage != "PENDING" || q != x.view().Request {
		return per.OriginalSet{}, ErrOldStaffChanged
	}
	return per.OriginalSet{Document: "OLD_STAFF", Files: []per.Original{x.form.File}}, nil
}

// authorize 核看回执绑定本版双方、当前资格和目录。
func (x *oldStaffCase) authorize(_ context.Context, _ *ent.Tx, r per.ViewRoute, set per.OriginalSet) (per.ViewGrant, error) {
	if !x.allowed(false) || !set.Valid("VERIFY") {
		return per.ViewGrant{}, ErrOldStaffDenied
	}
	return per.ViewGrant{Route: r, Member: int64(x.me.MembershipID), Qualification: x.User.Epoch, Source: x.doc.BasisDigest,
		Scope: x.viewScope(), Allowed: true}, nil
}

// verifyGrant 不接受同一人其他任务的核验职责。
func (x *oldStaffCase) verifyGrant(_ context.Context, _ *ent.Tx, g per.ViewGrant) error {
	if g.Route != x.view().Request.Route || g.Source != x.doc.BasisDigest || x.doc.Stage != "PENDING" {
		return ErrOldStaffChanged
	}
	return nil
}

// viewScope 授权撤回后即使重新授予原角色，旧核看凭据也不再有效。
func (x *oldStaffCase) viewScope() string {
	maker := x.team.Members[uint32(x.doc.OwnerMember)]
	v, _ := x.fields.Resolve(x.form.Company, x.doc.OrgID)
	return orgDigest(x.doc.BasisDigest, x.doc.Version, x.team.Catalog.Version, x.User.Epoch, x.me.BindingID,
		v.Company, v.Store, oldStaffSources(maker), oldStaffSources(x.me))
}

// oldStaffSources 排序后固定直授和角色的原行，不依赖数据库返回顺序。
func oldStaffSources(m *scopeproof.Colleague) []string {
	keys := make([]string, 0, len(m.Rows))
	for _, r := range m.Rows {
		keys = append(keys, orgDigest(r.AssignmentID, r.DirectID, r.GrantID, r.ItemID, r.ObjectID))
	}
	slices.Sort(keys)
	return keys
}
