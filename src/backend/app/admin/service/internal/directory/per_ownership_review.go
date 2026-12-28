// 用户管理核对人和复核人必须独立于本人及原单历任经办，权限按办理当时重算。
package directory

import (
	"errors"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// ownershipChecker 只保存本次真实的人员绑定编号和账号代次，不存姓名或证件。
type ownershipChecker struct {
	User           uint32 // 核对人账号
	Member         uint32 // 账套成员
	Binding        int64  // 实际绑定
	BindingVersion int64  // 核对时的绑定版本
	Epoch          int64  // 账号代次
}

// validOwnership 各动作只接受自己所需的输入，复核不能改写核对依据。
func validOwnership(q *api.EntryOwnershipRequest) bool {
	blank := q.Conclusion == "" && q.OriginalUserId == 0 && !q.DocumentChecked && !q.HistoryChecked && !q.OwnershipChecked
	if q.Action == "READ" {
		return blank && q.Reason == "" && q.RequestId == "" && q.Previous == "" && q.Version == "" && q.RevisionId == ""
	}
	if !validKey(q.RequestId) {
		return false
	}
	if q.Action == "PAUSE" {
		return blank && ownershipNote(q.Reason)
	}
	return validOwnershipDecision(q)
}

// validOwnershipDecision 无法确认时仅允许停办，确定归属须核全三项。
func validOwnershipDecision(q *api.EntryOwnershipRequest) bool {
	if q.Action == "CHECK" && q.Conclusion == "UNRESOLVED" {
		return q.OriginalUserId == 0 && ownershipNote(q.Reason)
	}
	// 作出确定结论时，两位管理人必须分别确认三项依据。
	if !q.DocumentChecked || !q.HistoryChecked || !q.OwnershipChecked {
		return false
	}
	restore := q.Conclusion == "RESTORE" && q.OriginalUserId == 0
	transfer := q.Conclusion == "TRANSFER" && q.OriginalUserId > 0
	if !restore && !transfer {
		return false
	}
	return q.Action == "CHECK" && ownershipNote(q.Reason) || q.Action == "REVIEW" && q.Reason == ""
}

// independent 同根原单所有经办人、本人及已核准别名均回避。
func (v *ownershipWork) independent(m *scopeproof.Colleague) bool {
	return m != nil && m.Person != "" && m.BindingID > 0 && !v.owners.excluded(m.Person, v.aliases) && int64(m.UserID) != v.access.UserID
}

// checkOrReview 保护凭据必须仍对应同一专号，不接受其他原因的禁登。
func (v *ownershipWork) checkOrReview(cmd *ent.HcmCommand) (*api.EntryOwnershipReply, error) {
	if !v.manager() || !v.independent(v.me) {
		return nil, ErrForbidden
	}
	if err := v.confirmPause(cmd.ID); err != nil {
		return nil, err
	}
	basis, err := v.basis()
	if err != nil {
		return nil, err
	}
	if v.input.Action == "CHECK" {
		return v.check(cmd, basis)
	}
	return v.review(cmd, basis)
}

// confirmPause 原专号、旧入口及停用代次均须一致。
func (v *ownershipWork) confirmPause(id int64) error {
	k, p := v.expiry(id), v.proof
	if p.State != "PAUSED" && p.State != "CHECKED" && p.State != "UNRESOLVED" {
		return ErrOwnershipChanged
	}
	if p.Access != k.Access || p.Version != k.Version || p.Epoch != k.Epoch+1 {
		return ErrOwnershipChanged
	}
	_, err := k.PausedEntry(v.ctx, v.Tx, v.doc.SubjectKey)
	return err
}

// basis 绑定历史、登记与原单各自版本都参加复算，不能只比较账号名。
func (v *ownershipWork) basis() (string, error) {
	if v.input.Conclusion == "TRANSFER" {
		if err := v.resolveOriginal(); err != nil {
			return "", err
		}
	}
	parties, err := v.parties()
	if err != nil {
		return "", err
	}
	// 原单外的绑定变化也会使复核依据失效。
	history, err := v.Tx.HcmPersonBinding.Query().Where(b.UserIDIn(v.access.UserID, int64(v.input.OriginalUserId))).Order(ent.Asc(b.FieldID)).All(v.ctx)
	if err != nil {
		return "", err
	}
	return orgDigest(v.doc.ID, v.doc.Version, v.doc.SubjectKey, v.doc.FillEpoch, v.row.ID, v.row.Version, v.reg.ID, v.reg.Version, v.access.ID, v.access.Version, history, parties, v.target.Subject, v.target.Owner), nil
}

// check 核对和暂停可以由同一管理员发起，存疑结论没有批准出口。
func (v *ownershipWork) check(cmd *ent.HcmCommand, basis string) (*api.EntryOwnershipReply, error) {
	p := &v.proof
	if p.State == "CHECKED" && v.stillPending(basis) {
		return nil, ErrOwnershipChanged
	}
	p.State = "CHECKED"
	if v.input.Conclusion == "UNRESOLVED" {
		p.State = "UNRESOLVED"
	}
	// 绑定号相同但核验依据已更新时，原结论也必须失效。
	binding, err := v.Tx.HcmPersonBinding.Get(v.ctx, v.me.BindingID)
	if err != nil {
		return nil, err
	}
	p.Checker = ownershipChecker{BindingVersion: binding.Version, User: v.Actor.UserID, Member: v.Actor.MembershipID, Binding: v.me.BindingID, Epoch: v.Actor.Epoch}
	p.Basis, p.Conclusion, p.Original = basis, v.input.Conclusion, v.input.OriginalUserId
	return v.finish(cmd)
}

// stillPending 变更选定账号或改填结论不能制造旧依据失效，须按上一份核对的对象重算。
func (v *ownershipWork) stillPending(basis string) bool {
	if !v.checkerCurrent() {
		return false
	}
	p := v.proof
	if p.Original == v.input.OriginalUserId {
		return p.Basis == basis
	}
	// 只按原回执解析旧账号，失效后才允许另提。
	prior := *v
	prior.target = data.EntryRegistration{}
	prior.input = &api.EntryOwnershipRequest{Conclusion: p.Conclusion, OriginalUserId: p.Original}
	old, err := prior.basis()
	if err != nil {
		return !errors.Is(err, ErrOwnershipChanged) && !errors.Is(err, roles.ErrConflict) && !ent.IsNotFound(err)
	}
	return p.Basis == old
}

// checkerCurrent 锁内复核原来的账号、绑定、代次、原账套和目录用户写权。
func (v *ownershipWork) checkerCurrent() bool {
	p := v.proof.Checker
	m := v.team.Members[p.Member]
	if !v.independent(m) || m.UserID != p.User || m.BindingID != p.Binding {
		return false
	}
	binding, err := v.Tx.HcmPersonBinding.Get(v.ctx, p.Binding)
	if err != nil || binding.Version != p.BindingVersion {
		return false
	}
	// 绑定未变仍须核实原账号、选账和目录权限。
	old := identity.Actor{UserID: p.User, MembershipID: p.Member, TenantID: v.Actor.TenantID, BookID: v.Actor.BookID, Epoch: p.Epoch}
	a, err := identity.OwnershipChecker(v.ctx, v.Tx, old)
	if err != nil {
		return false
	}
	codes, err := Codes(v.ctx, v.Tx.Client(), a)
	return err == nil && Allowed(codes, "user", true)
}

// review 只核准上一份确定结论。旧页、失权和本人自审均不生效。
func (v *ownershipWork) review(cmd *ent.HcmCommand, basis string) (*api.EntryOwnershipReply, error) {
	p := v.proof
	if p.State != "CHECKED" || p.Basis != basis || p.Conclusion != v.input.Conclusion || p.Original != v.input.OriginalUserId || !v.checkerCurrent() {
		return nil, ErrOwnershipChanged
	}
	m := v.team.Members[p.Checker.Member]
	if m.UserID == v.Actor.UserID || perstore.PolicyPerson(m.Person, v.aliases) == perstore.PolicyPerson(v.me.Person, v.aliases) {
		return nil, ErrForbidden
	}
	// 一次复核只允许执行冻结的那一种结论。
	if p.Conclusion == "TRANSFER" {
		return v.transfer(cmd)
	}
	if err := v.expiry(cmd.ID).ResumeEntry(v.ctx, v.Tx, v.doc.SubjectKey); err != nil {
		return nil, err
	}
	v.proof.State = "RESTORED"
	return v.publishReceipt(cmd)
}

// reply 受控回执不包含人员资料，缺少另一名合格复核人时始终保持暂停。
func (v *ownershipWork) reply() *api.EntryOwnershipReply {
	messages := map[string]string{"TRANSFERRED": "已交回原账号，请用原账号重新登录后继续填写原单。", "": "尚未暂停。", "PAUSED": "已暂停，请由用户管理核实归属。", "UNRESOLVED": "归属不明，保持暂停，请补齐依据后重新核对。",
		"CHECKED": "已核对，须由另一位有用户管理写权的独立人员复核。如无合格人员，请补齐后再办，期间保持暂停。", "RESTORED": "已解除暂停，请重新登录我的入职。"}
	return &api.EntryOwnershipReply{State: v.proof.State, Receipt: fmt.Sprint(v.last), RevisionId: fmt.Sprint(v.doc.RevisionID), Version: fmt.Sprint(v.doc.Version), Message: messages[v.proof.State]}
}

// read 只有可独立核对的管理人能读在办依据，经办仅能看到保护状态。
func (v *ownershipWork) read() (*api.EntryOwnershipReply, error) {
	out := v.reply()
	if !v.manager() || !v.independent(v.me) || v.last == 0 || v.proof.State == "RESTORED" {
		return out, nil
	}
	if v.proof.Original != 0 && v.originalSelf() {
		return nil, ErrForbidden
	}
	out.SuspendedUserId, out.Conclusion, out.OriginalUserId = uint32(v.access.UserID), v.proof.Conclusion, v.proof.Original
	// 已验证独立身份，只按上次回执定位密封依据。
	q := data.SecretRead{User: int64(v.Actor.UserID), Binding: v.me.BindingID, Ref: data.SecretRef{ID: v.proof.Secret}}
	reason, err := v.profileStore.OwnershipReason(v.ctx, v.Tx, v.use(v.last), q)
	if err != nil {
		return nil, err
	}
	out.Reason = reason
	return out, nil
}

// use 每条原因仅对应其自身的原单与核实命令。
func (v *ownershipWork) use(id int64) data.SecretUse {
	d := v.doc
	return data.SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Company: d.CompanyKey, Subject: d.SubjectKey, Command: id, Scope: fmt.Sprintf("ownership:%d", id)}
}
