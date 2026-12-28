// 每个已选择的登记在开户事务内确定唯一来源。重放只读真实命令和草稿。
package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	batch "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	line "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// lockRegistration 先锁定企业原登记，再查受理行，冲突时停止。
func (x *intakeIssuer) lockRegistration(ctx context.Context) error {
	p, f := x.job.Intake.Upload, x.k.Person
	v, err := x.tx.HcmPerRegistration.Query().Where(reg.TenantID(p.Tenant), reg.RegKey(f.RegKey), reg.TemplateID(p.Edition),
		reg.IssueBookID(p.Book), reg.CompanyKey(f.Company), reg.IssuerMember(p.Member), reg.AliasIDIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	// 锁内按预发或已受理状态还原预检主体，防止中途换人。
	if directory.IntakeSubject(v) != f.Subject {
		return roles.ErrConflict
	}
	x.reg = v
	return x.checkRegistration(ctx)
}

// checkRegistration 只接受有原单的重放和未曾受理的预发号。
func (x *intakeIssuer) checkRegistration(ctx context.Context) error {
	v := x.reg
	if v.State == "VERIFIED" && v.CaseID != nil {
		return nil
	}
	if v.State != "ISSUED" || v.CaseID != nil {
		return roles.ErrConflict
	}
	// 有未判明的原行时不能按新人重复办理。
	found, err := x.tx.HcmPerImportLine.Query().Where(line.TenantID(v.TenantID), line.RegistrationID(v.ID)).Exist(ctx)
	if err != nil || found {
		return roles.ErrConflict
	}
	return nil
}

// selectRow 在原上传批登记选择，与后续子命令、原单一起提交。
func (x *intakeIssuer) selectRow(ctx context.Context) error {
	b, err := x.batch(ctx)
	if err != nil {
		return err
	}
	u := x.k.Group
	g, err := x.tx.HcmPerGroup.Create().SetTenantID(u.Tenant).SetBookID(u.Book).SetBatchID(b.ID).SetGroupKey(u.Key).SetDigest(u.Digest).
		SetState("SELECTED").SetSelectedAt(x.at.Now).Save(ctx)
	if err != nil {
		return err
	}
	// 受理尝试是本人的原始开户命令，不共用上传号。
	id := rand.Text()
	item, err := x.tx.HcmPerItem.Create().SetTenantID(u.Tenant).SetBookID(u.Book).SetGroupID(g.ID).SetSourceSystem("PER").SetSourceKind("ENTRY").
		SetSourceKey(u.Key).SetSourceVersion(fmt.Sprint(x.reg.Version)).SetSheetKey(x.row.Tab).SetRowNo(int32(x.row.Line)).SetDigest(x.row.Sum()).SetIssues([]byte("[]")).SetDataRef(id).Save(ctx)
	if err != nil {
		return err
	}
	x.attempt = importAttempt(g, id, u, item.ID)
	return nil
}

// importAttempt 锚定真实批次、行号、组与尝试。
func importAttempt(g *ent.HcmPerGroup, id string, u perstore.ImportGroup, item int64) perstore.ImportAttempt {
	ref := perstore.ImportRef{Tenant: g.TenantID, Book: g.BookID, Group: g.ID, Batch: g.BatchID, Key: g.GroupKey, Digest: g.Digest, Attempt: id}
	return perstore.ImportAttempt{Ref: ref, Unit: u, Items: map[int]int64{u.Lines[0].Row: item}}
}

// batch 逐人处理仍保留同一份原件、授权范围及首次截止。
func (x *intakeIssuer) batch(ctx context.Context) (*ent.HcmPerBatch, error) {
	p, b := x.job.Intake.Upload, x.k.Basis
	src, err := x.tx.HcmPerBatch.Query().Where(batch.TenantID(p.Tenant), batch.BookID(p.Book), batch.CommandID(p.Command)).ForUpdate().Only(ctx)
	if err == nil {
		if src.Digest != p.Digest || src.ScopeDigest != b.Scope || src.BindingID != p.Binding {
			return nil, roles.ErrConflict
		}
		return src, nil
	}
	if !ent.IsNotFound(err) {
		return nil, err
	}
	// 首传时钟来自服务器存档。
	return x.tx.HcmPerBatch.Create().SetTenantID(p.Tenant).SetBookID(p.Book).SetKind("IMPORT").SetOwnerID(int64(x.job.Repo.Store.Session.UserID)).
		SetBindingID(p.Binding).SetCommandID(p.Command).SetScopeDigest(b.Scope).SetSnapshotVersion(x.at.Guard).SetCriteria([]byte(`{"version":1,"template":"ENTRY"}`)).
		SetDigest(p.Digest).SetState("WAITING").SetCreatedAt(b.First).SetExpiresAt(b.First.Add(24 * time.Hour)).Save(ctx)
}

// replay 真实登记只对应一张原入职单，换文件或物理行序时仍须核原摘要。
func (x *intakeIssuer) replay(ctx context.Context) (perstore.ImportReceipt, error) {
	v, err := x.tx.HcmPerImportLine.Query().Where(line.TenantID(x.reg.TenantID), line.RegistrationID(x.reg.ID), line.CaseID(*x.reg.CaseID)).Only(ctx)
	if err != nil || v.RevisionID == nil || v.CommandID == nil {
		return perstore.ImportReceipt{}, roles.ErrConflict
	}
	g, err := x.tx.HcmPerGroup.Get(ctx, v.GroupID)
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	u := x.k.Group
	u.Digest = g.Digest
	u.Lines = []perstore.ImportRoute{{Row: int(v.RowNo), Book: v.BookID, Origin: u.Key}}
	x.attempt = importAttempt(g, v.AttemptKey, u, v.ItemID)
	// 不能把同一人的另一次尝试或其他单据当作本次回执。
	r := x.receipt(*v.CaseID, *v.RevisionID, *v.CommandID)
	r.State = g.State
	l, err := perstore.LoadImportLedger(ctx, x.tx.Client(), []perstore.ImportRef{r.Ref})
	if err != nil || !l.Confirms(x.attempt, r) {
		return perstore.ImportReceipt{}, roles.ErrConflict
	}
	return r, nil
}

// receipt 命令与首版修订的联系由原件账本再行核实。
func (x *intakeIssuer) receipt(id, rev, cmd int64) perstore.ImportReceipt {
	k, route := x.attempt.Ref, x.attempt.Unit.Lines[0]
	m := perstore.ImportMirror{Attempt: k.Attempt, Command: cmd, CommandBook: k.Book, CommandCase: id, Revision: rev, RevisionBook: k.Book, RevisionCase: id, Use: "DRAFT"}
	l := perstore.ImportLink{Ref: k, Item: x.attempt.Items[route.Row], Route: route, Mirror: m}
	return perstore.ImportReceipt{Ref: k, Case: id, Revision: rev, Lines: []perstore.ImportLink{l}, State: "ACCEPTED"}
}

// accept 使用已写入的发单命令、草稿修订和登记归档。
func (x *intakeIssuer) accept(ctx context.Context, r perstore.ImportReceipt) error {
	k, l := r.Ref, r.Lines[0]
	err := x.tx.HcmPerGroup.UpdateOneID(k.Group).SetState("ACCEPTED").SetCaseID(r.Case).SetRevisionID(r.Revision).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	return x.tx.HcmPerImportLine.Create().SetTenantID(k.Tenant).SetBookID(k.Book).SetSourceBookID(k.Book).SetAttemptKey(k.Attempt).
		SetSubjectKey(x.k.Person.Subject).SetRegistrationID(x.reg.ID).SetCompanyKey(x.job.Company).SetBatchID(k.Batch).SetGroupID(k.Group).
		SetItemID(l.Item).SetRowNo(int32(l.Route.Row)).SetCommandID(l.Mirror.Command).SetCaseID(r.Case).SetRevisionID(r.Revision).SetState("DRAFT").Exec(ctx)
}
