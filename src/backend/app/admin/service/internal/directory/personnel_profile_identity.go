// 姓名与证件走独立一步审批，批准前不改现值，批准后在同一事务自动采用。
package directory

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"google.golang.org/protobuf/proto"
)

// ProfileIdentitySubmit 服务层已完成密封与锁内授权，只把受控引用交给审批。
type ProfileIdentitySubmit struct {
	Draft        *data.MaterialDraft   // 正式上传并核验的资料草稿
	NameDocument *api.NameDocument     `json:"-"` // 本人新证件，仅在本次事务单独归档
	Person       int64                 // 已核人员根
	Field        string                // NAME 或 ID
	Kind         string                // 证件种类
	Secret       int64                 // 新值密文
	Proof        int64                 // 独立证明
	Reason       int64                 // 变更原因
	Basis        string                // 发起时范围依据
	Profile      string                // 发起时现值摘要
	Subject      string                // 已核自然人键
	Previous     int64                 // 当前资料行
	Expected     int64                 // 当前资料行版本
	Works        []ProfileWork         // 全部受影响工作
	Submitter    per.ProfileGrant      // 提交时完整授权
	Checks       ProfileIdentityChecks // 锁内证据
	Action       string                // requestName 或 requestIdentity
	Day          string                // 当地业务日
}

// ProfileIdentityChecks 与审批载荷分离，避免服务层直接依赖原单结构。
type ProfileIdentityChecks struct {
	ProofRef     int64  // 证明
	Verified     bool   // 证件及本人已核
	MatchClear   bool   // 查重已排除他人
	DocumentName bool   // 证件姓名已核
	Holder       bool   // 持卡人已核
	EffectiveDay string // 当地生效日
	ValidThrough string // 证件最后有效日
	ExpiryProof  int64  // 过期另行核实凭据
}

// ProfileIdentityReply 只返回原单定位，不暴露证件值。
type ProfileIdentityReply struct {
	State      string // 审批状态
	CaseID     int64  // 原单
	RevisionID int64  // 修订
	RevisionNo int64  // 修订号
	Version    int64  // 修订版本
	Generation int32  // 受理代次
}

// SubmitIdentity 建立独立原单并立即送审，重复请求由外层命令回放。
func (p *ProfileSession) SubmitIdentity(cmd *ent.HcmCommand, in ProfileIdentitySubmit) (*ProfileIdentityReply, error) {
	if cmd == nil || !in.valid() {
		return nil, ErrInvalid
	}
	person, err := p.Person(in.Person)
	if err != nil || person.PersonKey != in.Subject || person.State != "ACTIVE" {
		return nil, ErrConflict
	}
	caseID, err := p.createIdentityCase(cmd, person, in)
	if err != nil {
		return nil, err
	}
	// 独立资料只有在当前姓名更正事务内才可登记。
	if in.NameDocument != nil {
		doc := data.NameDocumentWrite{Document: in.NameDocument, Case: caseID, Work: in.Works[0].Use.Work, Command: cmd.ID, Actor: workActor(p.x.me), At: p.x.Now}
		if err = p.x.profileStore.SaveNameDocument(p.x.ctx, p.x.Tx, doc); err != nil {
			return nil, err
		}
	}
	return p.respondIdentity(caseID)
}

// valid 只接受正式资料字段及完整受控引用。
func (in ProfileIdentitySubmit) valid() bool {
	if in.Person <= 0 || in.Subject == "" || in.Field != "NAME" && in.Field != "ID" || in.Secret <= 0 || in.Proof <= 0 ||
		in.Reason <= 0 || in.Basis == "" || in.Profile == "" || in.Previous < 0 || in.Expected < 0 || len(in.Works) == 0 {
		return false
	}
	return in.Action == profileAction(in.Field) && in.Submitter.Covers(in.Action, in.WorkIDs())
}

// WorkIDs 返回本次授权必须覆盖的工作编号。
func (in ProfileIdentitySubmit) WorkIDs() []int64 {
	out := make([]int64, 0, len(in.Works))
	for _, w := range in.Works {
		out = append(out, w.Use.Work)
	}
	return out
}

// createIdentityCase 原单使用独立稳定键，门店仍由目录对象和稳定键共同核对。
func (p *ProfileSession) createIdentityCase(cmd *ent.HcmCommand, person *ent.HcmPerPerson, in ProfileIdentitySubmit) (int64, error) {
	primary := in.Works[0]
	if _, err := strconv.ParseInt(primary.Store, 10, 64); err != nil || primary.Store == "0" {
		return 0, ErrInvalid
	}
	// 归单时已建原单，提交只冻结原草稿及其证明。
	if in.Draft != nil {
		return p.submitProofDraft(person, in)
	}
	row, err := p.x.Tx.HcmCase.Create().SetTenantID(int64(p.x.Actor.TenantID)).SetBookID(p.x.Actor.BookID).
		SetBusinessCode("PER").SetObjectKey(fmt.Sprintf("profile:%s:%d", person.PersonKey, cmd.ID)).
		SetCompanyKey(primary.Use.Company).SetCurrentNo(1).Save(p.x.ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, p.fillIdentityCase(row, person, in)
}

// fillIdentityCase 写入冻结修订和独立 IDENTITY 办理记录。
func (p *ProfileSession) fillIdentityCase(row *ent.HcmCase, person *ent.HcmPerPerson, in ProfileIdentitySubmit) error {
	primary := in.Works[0]
	body := p.identityPayload(primary, person, in)
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	rev, err := p.x.Tx.HcmRevision.Create().SetTenantID(int64(p.x.Actor.TenantID)).SetBookID(p.x.Actor.BookID).
		SetCaseID(row.ID).SetRevisionNo(1).SetFormKey("profile").SetFormVersion("1").SetSubjectKey(primary.Store).
		SetOwnerMemberID(int64(p.x.me.MembershipID)).SetOwnerBindingID(p.x.me.BindingID).SetPayload(raw).SetApprovalState("DRAFT").Save(p.x.ctx)
	if err != nil {
		return err
	}
	return p.createIdentityDocket(row, rev, in)
}

// identityPayload 只存受控引用、范围和证据，不复制姓名或证件号码。
func (p *ProfileSession) identityPayload(primary ProfileWork, person *ent.HcmPerPerson, in ProfileIdentitySubmit) approvalPayload {
	profile := &profilePayload{Attached: in.Draft != nil, Field: in.Field, Person: in.Person, Secret: in.Secret, Proof: in.Proof, Reason: in.Reason,
		Kind: in.Kind, Basis: in.Basis, Profile: in.Profile, Subject: in.Subject, Previous: in.Previous, Expected: in.Expected,
		Submitter: in.Submitter, Checks: profileIdentityChecks(in.Checks), Action: in.Action, Day: in.Day}
	for _, w := range in.Works {
		profile.Works = append(profile.Works, profileWorkBasis{Work: w.Use.Work, Book: w.Use.Book, Company: w.Use.Company, Object: w.Object, Store: w.Store, Until: w.Use.Until})
	}
	day := in.Day
	body := approvalPayload{SourceSystem: "PER", entryPayload: entryPayload{Profile: profile, Owner: p.x.me.Person, Store: primary.Store,
		Object: primary.Object, Key: person.PersonKey, Version: "1", Digest: in.Profile, Segment: rand.Text(),
		Data: &api.PersonnelDraftData{ArrivalDate: &day, EmployerKey: &primary.Use.Company}}}
	return body
}

// createIdentityDocket 原单主体为人员根，门店对象和稳定键分别登记。
func (p *ProfileSession) createIdentityDocket(row *ent.HcmCase, rev *ent.HcmRevision, in ProfileIdentitySubmit) error {
	primary := in.Works[0]
	store, err := strconv.ParseInt(primary.Store, 10, 64)
	if err != nil || store <= 0 {
		return ErrInvalid
	}
	day, err := time.Parse(time.DateOnly, in.Day)
	if err != nil {
		return ErrInvalid
	}
	// 原单登记当前人员、门店和冻结业务日，不复制敏感资料。
	return p.x.Tx.HcmPerDocket.Create().SetTenantID(int64(p.x.Actor.TenantID)).SetBookID(p.x.Actor.BookID).
		SetCaseID(row.ID).SetRootCaseID(row.ID).SetRevisionID(rev.ID).SetKind("IDENTITY").SetSubjectKey(in.Subject).
		SetPersonID(in.Person).SetCompanyKey(primary.Use.Company).SetOrgID(store).
		SetOwnerMember(int64(p.x.me.MembershipID)).SetOwnerBindingID(p.x.me.BindingID).SetOwnerEpoch(1).SetMatchEpoch(1).
		SetEffectiveOn(day).SetStage("SUBMIT").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest(in.Basis).SetForm([]byte(fmt.Sprintf(`{"field":%q}`, in.Field))).Exec(p.x.ctx)
}

// respondIdentity 预览只取得服务器证明，写入才推进审批与派单。
func (p *ProfileSession) respondIdentity(caseID int64) (*ProfileIdentityReply, error) {
	t, err := p.identityTicket(caseID)
	if err != nil {
		return nil, err
	}
	base := &api.PersonnelApprovalAction{Action: "SUBMIT", CaseId: fmt.Sprint(caseID),
		RevisionNo: fmt.Sprint(t.Value.Number), ExpectedVersion: fmt.Sprint(t.Value.Version)}
	// 先计算服务器证明，确认写入再推进版本和任务。
	preview, err := t.previewIdentity(base)
	if err != nil {
		return nil, err
	}
	return p.writeIdentity(caseID, base, preview)
}

// identityTicket 按原单号取唯一当前修订票据。
func (p *ProfileSession) identityTicket(caseID int64) (*approvalTicket, error) {
	rows, err := p.x.approvalTickets(caseID)
	if err != nil || len(rows) != 1 {
		return nil, ErrConflict
	}
	return rows[0], nil
}

// writeIdentity 在新票据上确认送审，内层复用已选规则和原证明。
func (p *ProfileSession) writeIdentity(caseID int64, base *api.PersonnelApprovalAction, preview *api.PersonnelApprovalReceipt) (*ProfileIdentityReply, error) {
	write := proto.Clone(base).(*api.PersonnelApprovalAction)
	write.RequestId, write.Proof = rand.Text(), preview.Proof
	// 预览会缓存规则，确认必须在新票据上重新选规则，不能沿用预览状态。
	fresh, err := p.identityTicket(caseID)
	if err != nil {
		return nil, err
	}
	write.RevisionNo = fmt.Sprint(fresh.Value.Number)
	write.ExpectedVersion, write.Generation = fmt.Sprint(fresh.Value.Version), fresh.Value.Generation
	// 内层按新票据实际规则和证明确认送审。
	if err := fresh.selectRule(); err != nil {
		return nil, err
	}
	req, err := fresh.approvalCommand(write)
	if err != nil {
		return nil, err
	}
	out, err := fresh.newApproval(write, req, true)
	if err != nil {
		return nil, err
	}
	return identityReply(out), nil
}

// previewIdentity 只计算证明，不推进办理记录或版本。
func (t *approvalTicket) previewIdentity(base *api.PersonnelApprovalAction) (*api.PersonnelApprovalReceipt, error) {
	if err := t.selectRule(); err != nil {
		return nil, err
	}
	req, err := t.approvalCommand(base)
	if err != nil {
		return nil, err
	}
	return t.perform(base, req, false)
}

// identityReply 只投影审批定位，不返回原单载荷。
func identityReply(out *api.PersonnelApprovalReceipt) *ProfileIdentityReply {
	return &ProfileIdentityReply{State: out.State, CaseID: parseInt(out.CaseId), RevisionID: parseInt(out.RevisionId),
		RevisionNo: parseInt(out.RevisionNo), Version: parseInt(out.Version), Generation: out.Generation}
}

// parseInt 回执字段固定为十进制文本，解析失败按零交由调用方判断。
func parseInt(raw string) int64 {
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// profileAction 与权限层动作名保持一致。
func profileAction(field string) string {
	if field == "NAME" {
		return "requestName"
	}
	if field == "ID" {
		return "requestIdentity"
	}
	return ""
}

// submitProofDraft 在已核归单修订上写入审批载荷；保留证明原件的来源单和有效用途。
func (p *ProfileSession) submitProofDraft(person *ent.HcmPerPerson, in ProfileIdentitySubmit) (int64, error) {
	d, rev := in.Draft.Docket, in.Draft.Revision
	if rev.ApprovalState != "DRAFT" || fmt.Sprint(d.OrgID) != in.Works[0].Store || rev.OwnerMemberID != d.OwnerMember || rev.OwnerBindingID != d.OwnerBindingID {
		return 0, ErrConflict
	}
	raw, err := json.Marshal(p.identityPayload(in.Works[0], person, in))
	if err != nil {
		return 0, err
	}
	// 经办与原单不变，送审后不再作为可上传草稿。
	if err = p.x.Tx.HcmRevision.UpdateOne(rev).SetSubjectKey(in.Works[0].Store).SetPayload(raw).Exec(p.x.ctx); err != nil {
		return 0, err
	}
	day, err := time.Parse(time.DateOnly, in.Day)
	if err != nil {
		return 0, ErrInvalid
	}
	return d.CaseID, p.x.Tx.HcmPerDocket.UpdateOne(d).SetEmploymentID(in.Works[0].Use.Work).SetEffectiveOn(day).SetStage("SUBMIT").AddVersion(1).Exec(p.x.ctx)
}
