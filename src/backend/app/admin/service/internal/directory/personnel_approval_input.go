// 送审按实际到岗日检查完整原件、身份核准和名额来源，预览不写任何受理行。
package directory

import (
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	// 核准行和原件均由后端提供。
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
)

// approvalInput 只有已完整保存的草稿才允许确认。
func (t *approvalTicket) approvalInput(c *flow.Decision) error {
	// 通过基础资格校验后才给出缺步骤的配置提示。
	nodes, err := flow.PersonnelNodes(t.row.FormKey, t.fixed.rule.Nodes, t.crossStore())
	if err != nil {
		return err
	}
	t.useNodes(nodes)
	// 资料版本按登记范围复核，随后才计算业务日和不可变摘要。
	if err = t.submitDocket(); err != nil {
		return err
	}
	if err := t.approvalInputValid(); err != nil {
		return err
	}
	day, err := time.Parse(time.DateOnly, t.body.Data.GetArrivalDate())
	if err != nil {
		return ErrInvalid
	}
	t.day = day
	// 提前结束按实际提交日重新核对末日和自然止日。
	if err = t.submitEnd(); err != nil {
		return err
	}
	return t.approvalTime(c)
}

// approvalInputValid 资料更正只核业务日和受控范围，其他表单核查缺项或名额来源。
func (t *approvalTicket) approvalInputValid() error {
	p := t.body
	// 资料更正只接受与冻结业务日一致的受控载荷。
	if p.Profile != nil {
		if p.Profile.Day == "" || p.Data.GetArrivalDate() != p.Profile.Day {
			return ErrInvalid
		}
		return nil
	}
	if p.Issued == nil && p.History == nil && p.Term == nil && len(entryMissing(p.Data)) != 1 || p.Data.GetEmployerKey() != t.record.CompanyKey {
		return ErrInvalid
	}
	return nil
}

// submitEnd 首次正式提交写入提交日并与摘要同事务更新，退回重提保留首次提交日。
func (t *approvalTicket) submitEnd() error {
	p := t.body
	if p.Term == nil || !endAssignment(p.Term.Axis) {
		return nil
	}
	// 首次提交日只在第一次正式提交时写入，跨日提交与摘要同一事务更新。
	today, err := t.businessToday()
	if err != nil {
		return err
	}
	again, err := t.endDraftResubmit()
	if err != nil {
		return err
	}
	if !again {
		p.Term.Submitted = today
	}
	// 重提沿用原提交日与摘要，按当前规则阶段重新核对。
	v, err := t.loadTerm()
	if err != nil {
		return conflictOf(err)
	}
	return t.checkSubmitEnd(v, again)
}

// checkSubmitEnd 首提只接受干净提交；重提沿用原提交日，只接受既有待审或到期退回。
func (t *approvalTicket) checkSubmitEnd(v *termChange, again bool) error {
	want := "SUBMIT"
	if again {
		want = "PENDING"
	}
	// 规则层只允许干净提交，越过自然止日或末日已过都要在此拒绝。
	if v.end == nil || v.end.plan.Action != want {
		return ErrConflict
	}
	// 首次提交日已变化，必须与冻结摘要一起更新。
	if !again {
		t.body.Digest = v.digest
	}
	return nil
}

// approvalTime 以账套当地的到岗日零点冻结执行时间。
func (t *approvalTicket) approvalTime(c *flow.Decision) error {
	p := t.body
	loc, err := time.LoadLocation(t.team.Book.TimeZone)
	if err != nil {
		return err
	}
	due, err := time.ParseInLocation(time.DateOnly, p.Data.GetArrivalDate(), loc)
	if err != nil {
		return ErrInvalid
	}
	// 不把预约日换算为服务器本地时区。
	digest, err := t.approvalDigest(t.row.Version)
	if err != nil {
		return err
	}
	c.Current = flow.Basis{RuleID: t.fixed.row.ID, Steps: int32(len(t.fixed.rule.Nodes)), Digest: digest, EffectiveAt: due}
	c.Preview, c.Complete = c.Current, true
	return nil
}

// approvalDigest 核准来源、字段、材料及单位与原经办人共同构成送审依据。
func (t *approvalTicket) approvalDigest(version int64) (string, error) {
	if t.owners != nil && t.owners.docket.Kind == "ENTRY_DATE" {
		return t.dateDigest(version)
	}
	if t.body.History != nil {
		return t.historyDigest(version)
	}
	p := t.body
	if p.Term != nil {
		return t.termDigest(version)
	}
	// 更正与正式发单按各自的冻结依据计算摘要。
	if p.Profile != nil {
		return t.profileDigest(version)
	}
	if p.Issued != nil {
		return t.issuedDigest(version)
	}
	return t.entryDigest(version)
}

// profileDigest 资料类别、范围、证据和受控引用共同冻结。
func (t *approvalTicket) profileDigest(version int64) (string, error) {
	return orgDigest(t.Value.Owner, t.row.ID, version, t.fixed.row.ID, t.fixed.rule, t.body.entryPayload, t.body.Profile), nil
}

// entryDigest 材料、占用和入职证据共同冻结。
func (t *approvalTicket) entryDigest(version int64) (string, error) {
	p := t.body
	v, err := per.RecordID(p.Version)
	if err != nil {
		return "", ErrConflict
	}
	q := perstore.Lookup{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Day: t.day, Store: p.Store, Key: p.Key, Version: v}
	// 入职要求原始材料和占用核准，异动已在上方单独核对。
	if err = t.approvalEvidence(q); err != nil {
		return "", err
	}
	refs, err := t.approvalMaterials()
	if err != nil {
		return "", err
	}
	// 提交冻结的是现有版本，不采信预览传入的资料。
	return orgDigest(t.Value.Owner, t.row.ID, version, t.fixed.row.ID, t.fixed.rule, p.entryPayload, t.body.SourceSystem, refs, t.seat), nil
}

// approvalEvidence 不替待核者自动建档，查重结果由同一企业内的原始依据产生。
func (t *approvalTicket) approvalEvidence(q perstore.Lookup) error {
	db, p := t.Tx.Client(), t.body
	company, sum, domain, err := q.EntryOrigin(t.ctx, db)
	if err != nil {
		return err
	}
	if company != t.record.CompanyKey || sum != p.Digest {
		return ErrConflict
	}
	t.body.SourceSystem = domain
	// 按当前企业重新查重。
	if _, err = q.EntryIdentity(t.ctx, t.Tx); err != nil {
		return err
	}
	return t.approvalUnit(q)
}

// approvalUnit 缺失受控审批件不能由浏览器伪造或以免占代替。
func (t *approvalTicket) approvalUnit(q perstore.Lookup) error {
	var err error
	p, company := t.body, t.record.CompanyKey
	if p.Issued != nil {
		t.day = q.Day
		_, err = t.issuedDigest(t.row.Version)
		return err
	}
	// 只有旧来源单回读批准件。
	t.seat, err = t.approvedEntrySeat(q)
	if err != nil {
		return err
	}
	if t.seat.Company != company || t.seat.Segment != p.Segment || t.seat.Quota != p.Data.GetQuotaKey() {
		return ErrConflict
	}
	return nil
}

// approvalMaterials 批量读入材料元数据，不信任客户端给出的材料数量。
func (t *approvalTicket) approvalMaterials() ([]*api.PersonnelMaterial, error) {
	p := t.body
	e := entrySession{workSession: t.workSession, owner: t.Value.Owner, input: &api.PersonnelDraftRequest{SourceKey: p.Key, SourceVersion: p.Version},
		access: personnelRead{q: policy.Request{Tenant: int64(t.Actor.TenantID)}}}
	// 只核对上传时的原始绑定，不给原人当前读取权，也不重写原件归属。
	e.owner.BindingID = t.row.OwnerBindingID
	out := p.reply(t.row)
	if err := e.listMaterials(out); err != nil {
		return nil, err
	}
	if len(out.Materials) == 0 {
		return nil, ErrInvalid
	}
	return out.Materials, t.sourceFiles(out.Materials)
}

// sourceFiles 只从私有文件根核对实际内容，审批不自动授予下载权。
func (t *approvalTicket) sourceFiles(refs []*api.PersonnelMaterial) error {
	ids := make([]uint32, 0, len(refs))
	for _, r := range refs {
		n, err := per.RecordID(r.FileId)
		if err != nil || n > 1<<32-1 {
			return ErrConflict
		}
		ids = append(ids, uint32(n))
	}
	return t.checkOriginals(ids, refs)
}

// checkOriginals 同一查询取全，逐一核对真实内容摘要和版本。
func (t *approvalTicket) checkOriginals(ids []uint32, refs []*api.PersonnelMaterial) error {
	rows, err := t.Tx.File.Query().Where(file.TenantID(t.Actor.TenantID), file.IDIn(ids...), file.DeletedAtIsNil(), file.ProviderEQ(file.ProviderLocal)).All(t.ctx)
	if err != nil {
		return err
	}
	files := map[string]*ent.File{}
	for _, f := range rows {
		files[fmt.Sprint(f.ID)] = f
	}
	// 引用或实际文件缺失均不可确认。
	for _, ref := range refs {
		if err = checkOriginal(files[ref.FileId], ref); err != nil {
			return err
		}
	}
	return nil
}

// checkOriginal 仅在原件大小、类型与摘要完全一致时通过。
func checkOriginal(f *ent.File, ref *api.PersonnelMaterial) error {
	if f == nil || f.FileGUID == nil || f.Size == nil || valueOf(f.ContentHash) != ref.Digest || valueOf(f.Extension) != ref.Extension {
		return ErrConflict
	}
	obj := perstore.MaterialObject{Key: *f.FileGUID, Size: *f.Size, Digest: ref.Digest, Version: ref.FileVersion, Extension: ref.Extension}
	_, err := obj.Bytes()
	return err
}
