// 交回原账号时先发现双方账号和核对人，再进企业锁内核实原单、双方档案和历史绑定。
package directory

import (
	"context"
	"errors"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ownershipTransaction 保护动作沿用原单锁，核对、复核额外锁定回执中的核对人和原账号。
func (w Workflow) ownershipTransaction(ctx context.Context, id int64, q *api.EntryOwnershipRequest, fn func(*workSession) error) error {
	if q.Action == "READ" || q.Action == "PAUSE" {
		return w.runPERAction(ctx, id, false, fn)
	}
	actor := w.Editor.Actor
	scope := &data.PERApprovalScope{Tenant: int64(actor.TenantID), Book: actor.BookID, Case: id}
	cmd := &perstore.Command{}
	op := roles.AccountOperation{Write: true, TargetID: q.OriginalUserId, Related: ownershipSubjects(scope), Run: w.perActionWork(scope, cmd, fn)}
	work := commandWork{cmd: cmd, op: op}
	err := workError(work.execute(ctx, SelfAccess{User: w.User, Store: w.Editor.Access}, actor))
	if errors.Is(err, ErrForbidden) || errors.Is(err, roles.ErrWorkBinding) {
		return w.refusal(ctx)
	}
	return err
}

// ownershipSubjects 锁前和企业锁后分别查键，集合改变由平台整体重试。
func ownershipSubjects(scope *data.PERApprovalScope) func(context.Context, *ent.Tx) ([]uint32, error) {
	related := approvalSubjects(scope)
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		ids, err := related(ctx, tx)
		if err != nil {
			return nil, err
		}
		d := &ent.HcmPerDocket{TenantID: scope.Tenant, BookID: scope.Book, CaseID: scope.Case}
		_, proof, err := latestOwnership(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		return append(ids, proof.Checker.User, proof.Original), nil
	}
}

// resolveOriginal 选择只提供账号编号。所属人员、有效成员和授权代次从主库求得。
func (v *ownershipWork) resolveOriginal() error {
	id := v.input.OriginalUserId
	if int64(id) == v.access.UserID {
		return ErrOwnershipChanged
	}
	bind, err := v.Tx.HcmPersonBinding.Query().Where(b.UserID(int64(id)), b.EndedAtIsNil()).ForUpdate().Only(v.ctx)
	if err != nil {
		return err
	}
	if bind.EvidenceRef == "" || bind.BoundAt.After(v.Now) {
		return ErrOwnershipChanged
	}
	return v.resolveOwner(bind)
}

// resolveOwner 账号对应的保留人必须仍有唯一原绑定。
func (v *ownershipWork) resolveOwner(bind *ent.HcmPersonBinding) error {
	session := entrySession{workSession: v.workSession}
	res, err := session.resolveSubject(bind.PersonKey)
	if err != nil {
		return err
	}
	// 历史账号及自然人别名必须只有一条生效绑定，原本人不能核对自己。
	if res.root == perstore.PolicyPerson(v.me.Person, v.aliases) {
		return ErrForbidden
	}
	owner, err := session.issueOwner(res.root, bind.PersonKey, res.aliases)
	if err != nil || owner.User != v.input.OriginalUserId || owner.Binding != bind.ID {
		return ErrOwnershipChanged
	}
	v.target = data.EntryRegistration{Subject: res.root, Owner: owner, Tenant: v.Actor.TenantID, At: v.Now}
	return v.target.CheckOriginal(v.ctx, v.Tx)
}

// originalSelf 读取待复核材料前同样检查原账号和自然人，无法核实就拒绝。
func (v *ownershipWork) originalSelf() bool {
	row, err := v.Tx.HcmPersonBinding.Query().Where(b.UserID(int64(v.proof.Original)), b.EndedAtIsNil()).Only(v.ctx)
	return err != nil || perstore.PolicyPerson(row.PersonKey, v.aliases) == perstore.PolicyPerson(v.me.Person, v.aliases)
}

// parties 复核时重算两边当前档案、已核归并及主体键，任一档案变化均须重新核对。
func (v *ownershipWork) parties() (string, error) {
	keys := []string{v.doc.SubjectKey, v.target.Subject}
	for key, root := range v.aliases {
		if root == v.doc.SubjectKey || root == v.target.Subject {
			keys = append(keys, key)
		}
	}
	rows, err := v.Tx.HcmPerPerson.Query().Where(p.TenantID(v.doc.TenantID), p.PersonKeyIn(keys...)).Order(ent.Asc(p.FieldID)).ForUpdate().All(v.ctx)
	if err != nil {
		return "", err
	}
	return orgDigest(rows), nil
}

// transfer 移交只替换本人和核准依据，登记摘要、公司、在办原单和当前修订不重建。
func (v *ownershipWork) transfer(cmd *ent.HcmCommand) (*api.EntryOwnershipReply, error) {
	a, g, d := v.target, v.reg, v.doc
	a.Tenant, a.Book, a.Case, a.Company = v.Actor.TenantID, d.BookID, d.CaseID, d.CompanyKey
	a.Command, a.Issuer, a.At = cmd.ID, v.Actor.MembershipID, v.Now
	a.Key, a.BodyDigest, a.ScopeDigest = g.RegKey, *g.BodyDigest, g.ScopeDigest
	a.VerifiedRef = fmt.Sprintf("ownership:%d:%d", v.last, cmd.ID)
	a.AfterVerified = data.AssociateEntry(a.Tenant)
	// 原账号与误开专号已经按平台顺序上锁，沿用同一事务完成绑定、在办和填写人切换。
	k := data.EntryTransfer{Original: a, Previous: v.expiry(cmd.ID), RegistrationVersion: g.Version, PreviousSubject: d.SubjectKey}
	if err := data.TransferPausedEntry(v.ctx, v.Tx, k); err != nil {
		return nil, err
	}
	v.proof.State = "TRANSFERRED"
	return v.publishReceipt(cmd)
}
