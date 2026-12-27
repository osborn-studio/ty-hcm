// 合拆核看按每侧的真实资料和当次核看目的登记。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ReadRecordIdentity 每次展示都重新核验实际受理和当前人员可见范围。
func (w Workflow) ReadRecordIdentity(ctx context.Context, in *api.RecordPairTarget) (*api.RecordIdentityView, error) {
	id, err := per.RecordID(in.GetCaseId())
	if err != nil || fmt.Sprint(id) != in.CaseId {
		return nil, ErrInvalid
	}
	var out *api.RecordIdentityView
	err = w.runPERAction(ctx, id, false, func(x *workSession) error {
		t, err := x.recordTicket(id)
		if err != nil {
			return err
		}
		// 核对双方资料前，重新检查本次申请依据。
		if err = t.checkInspection(in.RevisionId); err != nil {
			return err
		}
		out, err = t.pair.display()
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// display 先复核原提交和当前办理责任，再交付未到期的号码。
func (z *recordCheck) display() (*api.RecordIdentityView, error) {
	if err := z.parties(); err != nil {
		return nil, err
	}
	a, err := z.identityGrant()
	if err != nil {
		return nil, err
	}
	d, err := a.View(z.ctx, z.Tx)
	if err != nil {
		return nil, err
	}
	return &api.RecordIdentityView{FromIdentity: d[0].Number, FromReceipt: d[0].Key, ToIdentity: d[1].Number, ToReceipt: d[1].Key}, nil
}

// originals 只有双方确无可用原号时免核看，各侧已展示回执只认本次许可。
func (z *recordCheck) originals(in *api.RecordPairReview, write bool) error {
	k := &z.check
	if k.From.Use != "AVAILABLE" && k.To.Use != "AVAILABLE" {
		if in.FromReceipt != "" || in.ToReceipt != "" {
			return ErrInvalid
		}
		return nil
	}
	a, err := z.identityGrant()
	if err != nil {
		return err
	}
	// 不接受单边回执替代两份。
	keys := [2]string{in.FromReceipt, in.ToReceipt}
	if err = a.Confirm(z.ctx, z.Tx, keys, write); err != nil {
		return err
	}
	k.From.Viewed, k.To.Viewed = k.From.Use == "AVAILABLE", k.To.Use == "AVAILABLE"
	return nil
}

// identityGrant 读取与实际采用时都按原案重核，不以旧的已看代替当前可读。
func (z *recordCheck) identityGrant() (data.RecordIdentityView, error) {
	k := &z.check
	k.From.Authorized, k.To.Authorized = true, true
	if !k.authorized() {
		return data.RecordIdentityView{}, ErrForbidden
	}
	r := z.viewRoute()
	if !r.Valid() {
		return data.RecordIdentityView{}, ErrForbidden
	}
	a := data.RecordIdentityView{Store: z.nameStore(), Route: r, Scope: orgDigest(r, k.Maker, k.Approver), Digest: orgDigest(z.row.ID, z.body.Digest, k.Traces)}
	// 已封、清除和未提供的原件都不传出，也不能借另一方替代。
	for _, p := range z.facts.Profiles {
		if k.From.Use == "AVAILABLE" && p.ID == k.From.Document {
			a.Sides[0] = p
		}
		if k.To.Use == "AVAILABLE" && p.ID == k.To.Document {
			a.Sides[1] = p
		}
	}
	return a, nil
}

// viewRoute 关联原经办代次和实办待办，同账号不同环节不能共用。
func (z *recordCheck) viewRoute() per.ViewRoute {
	k := &z.check
	r := per.ViewRoute{Tenant: k.Tenant, Book: k.Book, Case: z.record.ID, Revision: z.row.ID, OwnerEpoch: z.owners.docket.OwnerEpoch,
		User: int64(z.Actor.UserID), Binding: z.me.BindingID, Purpose: "OWNER"}
	if k.Step == "APPROVING" {
		task := z.pool.task
		r.Purpose, r.Task, r.Pool, r.Generation, r.Step = "APPROVAL", task.ID, z.pool.chosen.ID, task.Generation, task.StepNo
	}
	return r
}

// fieldGrant 批量读公司与门店版本，按当次实际角色逐段检查两份核对所需的资料。
func (z *recordCheck) fieldGrant() error {
	var companies []string
	for _, w := range z.body.Pair.Scope {
		companies = append(companies, w.Company)
	}
	versions, err := perstore.LoadFieldVersions(z.ctx, z.Tx.Client(), z.check.Tenant, companies)
	if err != nil {
		return err
	}
	// 终审和执行时同时复核原经办的字段资格。
	if err = z.bindFields(versions, &z.check.Maker, "handle"); err != nil || z.check.Step == "DRAFT" {
		return err
	}
	return z.bindFields(versions, &z.check.Approver, "approve")
}

// bindFields 两侧的字段版本同时绑定到原受理与核看凭据。
func (z *recordCheck) bindFields(versions perstore.FieldVersions, g *per.ProfileGrant, duty string) error {
	var stamps []string
	// 授权退回公司版后也不可沿用独立版核看凭据。
	for _, w := range z.body.Pair.Scope {
		org, err := per.RecordID(w.Store)
		p, ok := versions.Resolve(w.Company, org)
		if err != nil || !ok || !p.Matrix.Allows(duty, "identity.number", false) || !p.Matrix.Allows(duty, "name", false) {
			return ErrForbidden
		}
		stamps = append(stamps, orgDigest(w, p.Company, p.Store))
	}
	g.Authority = orgDigest(g.Authority, stamps)
	return nil
}
