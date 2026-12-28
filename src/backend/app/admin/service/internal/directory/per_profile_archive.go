// 资料及合拆只附加当时核准的授权依据，审批、接手和终审身份以公共原单参与记录为准。
package directory

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProfileArchive 限原提交、批准或执行的已持锁事务，禁止从当前候选反推冻结事实。
type ProfileArchive struct {
	Ctx context.Context // 本次命令上下文
	Tx  *ent.Tx         // 同一事务内查看原修订参与和决定
}

// profileRecord 只保存权限依据，不落姓名、证件号码、卡号或照片。
type profileRecord struct {
	Key     per.ApprovalKey  // 对应原业务
	Command int64            // 提交或最终批准命令
	Role    string           // 参与角色
	Grant   per.ProfileGrant // 当时已核实际人、代理人和范围
}

// profileRole 业务动作与参与角色分离，批准事件始终为 APPROVE。
func profileRole(kind, action string) string {
	switch kind {
	case "NAME", "ID":
		if action == "approve" {
			return "APPROVER"
		}
		if kind == "NAME" && action == "requestName" || kind == "ID" && action == "requestIdentity" {
			return "SUBMITTER"
		}
	// 合拆使用分方向的动作，不能套用通用资料修改的批准动作。
	case "MERGE", "SPLIT":
		return resolutionRole(kind, action)
	case "PER_ENTRY":
		if action == "approveEntry" {
			return "APPROVER"
		}
	}
	return ""
}

// resolutionRole 合拆两方向的经办和审批授权均不可交叉使用。
func resolutionRole(kind, action string) string {
	if action == "APPROVE_"+kind {
		return "APPROVER"
	}
	if action == kind {
		return "SUBMITTER"
	}
	return ""
}

// Freeze 仅由原业务在同一命令中调用，旧修订缺证不得在续办时调用此方法回填。
func (a ProfileArchive) Freeze(key per.ApprovalKey, command int64, grant per.ProfileGrant) error {
	rec := profileRecord{Key: key, Command: command, Role: profileRole(key.Kind, grant.Action), Grant: grant}
	if err := a.check(rec); err != nil {
		return err
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	// 凭据同时绑定实际操作者、审批动作和原授权摘要。
	row := a.Tx.HcmPerEvidence.Create().SetTenantID(key.Tenant).SetBookID(key.Book).SetRevisionID(key.Revision).
		SetCommandID(command).SetEventKey("PROFILE_" + rec.Role).SetEdition(1).SetBasis(raw).SetDigest(orgDigest(rec)).
		SetActorKey(grant.Actor).SetMemberID(grant.Member).SetBindingID(grant.Binding)
	if grant.Principal != "" {
		row.SetPrincipalKey(grant.Principal)
	}
	return row.Exec(a.Ctx)
}

// check 原参与、业务类型和原修订三者均须一致。
func (a ProfileArchive) check(rec profileRecord) error {
	k, g := rec.Key, rec.Grant
	if a.Ctx == nil || a.Tx == nil || rec.Command <= 0 || rec.Role == "" || rec.Role != profileRole(k.Kind, g.Action) || !g.SameAuthority(g) {
		return roles.ErrConflict
	}
	// 必须能从当前修订的参与记录找到同一命令下的实际人。
	part, err := a.Tx.HcmPerInvolvement.Query().Where(i.TenantID(k.Tenant), i.BookID(k.Book), i.RevisionID(k.Revision),
		i.CommandID(rec.Command), i.RoleCode(rec.Role), i.RoleBindingID(g.Binding), i.RoleMemberID(g.Member), i.RolePersonKey(g.Actor)).Only(a.Ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	if valueOf(part.RolePrincipalKey) != g.Principal || part.BindingID != g.Binding || part.MemberID != g.Member || part.ActorKey != g.Actor || valueOf(part.PrincipalKey) != g.Principal {
		return roles.ErrConflict
	}
	return a.decision(rec, part.CaseID)
}

// decision 提交读原提交绑定，批准只认已批准修订和实办人的同命令决定。
func (a ProfileArchive) decision(rec profileRecord, id int64) error {
	k, g := rec.Key, rec.Grant
	if err := a.business(k, id); err != nil {
		return err
	}
	rev := a.Tx.HcmRevision.Query().Where(r.ID(k.Revision), r.TenantID(k.Tenant), r.BookID(k.Book), r.CaseID(id))
	if rec.Role == "SUBMITTER" {
		return archiveFound(rev.Where(r.SubmittedAtNotNil(), r.SubmitterBindingID(g.Binding)).Exist(a.Ctx))
	}
	// 冻结批准还须确认本修订已经获批，不能用提交动作代替。
	if err := archiveFound(rev.Where(r.ApprovalState("APPROVED"), r.DecidedAtNotNil()).Exist(a.Ctx)); err != nil {
		return err
	}
	principal := e.PrincipalKeyIsNil()
	if g.Principal != "" {
		principal = e.PrincipalKey(g.Principal)
	}
	return archiveFound(a.Tx.HcmPerEvidence.Query().Where(e.TenantID(k.Tenant), e.BookID(k.Book), e.RevisionID(k.Revision), e.CommandID(rec.Command),
		e.EventKey("APPROVE"), e.BindingID(g.Binding), e.MemberID(g.Member), e.ActorKey(g.Actor), principal).Exist(a.Ctx))
}

// business 仅核单据种类，不依赖已经移交的当前经办人。
func (a ProfileArchive) business(k per.ApprovalKey, id int64) error {
	kind := k.Kind
	switch kind {
	case "PER_ENTRY":
		kind = "ENTRY"
	case "NAME", "ID":
		kind = "IDENTITY"
	case "MERGE", "SPLIT":
		kind = "RESOLUTION"
	}
	return archiveFound(a.Tx.HcmPerDocket.Query().Where(d.TenantID(k.Tenant), d.BookID(k.Book), d.CaseID(id), d.Kind(kind)).Exist(a.Ctx))
}

// archiveFound 查无凭据统一按原依据不足处理。
func archiveFound(ok bool, err error) error {
	if err == nil && !ok {
		return roles.ErrConflict
	}
	return err
}

// read 每次从原修订读取，同步验证证据摘要和实际参与人。
func (a ProfileArchive) read(k per.ApprovalKey, role string) (per.SavedApproval, error) {
	var out per.SavedApproval
	if a.Ctx == nil || a.Tx == nil {
		return out, roles.ErrConflict
	}
	row, err := a.Tx.HcmPerEvidence.Query().Where(e.TenantID(k.Tenant), e.BookID(k.Book), e.RevisionID(k.Revision), e.EventKey("PROFILE_"+role), e.Edition(1)).Only(a.Ctx)
	if err != nil {
		return out, err
	}
	// 读回时同时比对授权原文、结构字段及冻结摘要。
	var rec profileRecord
	if json.Unmarshal(row.Basis, &rec) != nil || rec.Key != k || rec.Command != row.CommandID || rec.Role != role || orgDigest(rec) != row.Digest {
		return out, roles.ErrConflict
	}
	g := rec.Grant
	if row.BindingID != g.Binding || row.ActorKey != g.Actor || row.MemberID != g.Member || valueOf(row.PrincipalKey) != g.Principal {
		return out, roles.ErrConflict
	}
	if err = a.check(rec); err != nil {
		return out, err
	}
	return per.SavedApproval{Key: k, ID: row.ID, Grant: g}, nil
}

// ReadApproved 只按原终审查找批准身份。
func (a ProfileArchive) ReadApproved(k per.ApprovalKey) (per.SavedApproval, error) {
	return a.read(k, "APPROVER")
}

// ReadSubmission 合拆与资料共用同一冻结读取，不把接手视为重新提交。
func (a ProfileArchive) ReadSubmission(k per.ApprovalKey) (ResolutionSubmission, error) {
	r, err := a.read(k, "SUBMITTER")
	return ResolutionSubmission(r), err
}

// CurrentAliases 资料采用时在办理锁内复用原审批的自然人归属，防止冻结后双方才被核实为同一人。
func (a ProfileArchive) CurrentAliases(actor roles.Actor) (map[string]string, error) {
	if a.Tx == nil || a.Ctx == nil || actor.TenantID == 0 {
		return nil, roles.ErrForbidden
	}
	x := &workSession{ctx: a.Ctx, Editor: roles.Editor{Tx: a.Tx, Actor: actor}}
	return x.approvalAliases()
}
