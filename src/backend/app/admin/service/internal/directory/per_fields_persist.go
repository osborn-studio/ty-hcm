// 公司及门店只追加版本，审计、原因和站内提醒随业务一同提交。
package directory

import (
	"encoding/json"
	"fmt"
	"math"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fp "go-wind-admin/app/admin/service/internal/data/ent/hcmperfieldpolicy"
)

// fieldAudit 不含原因原文，历史必须重新授权并按密文引用核查。
type fieldAudit struct {
	Record   *api.FieldRecord `json:"record"`           // 不含说明和姓名
	ReasonID int64            `json:"reasonRef,string"` // 同企业受控说明
}

// persist 旧记录仅关闭，不能覆盖原矩阵、原因或登记人。
func (p *fieldPlan) persist(cmd *ent.HcmCommand, reason string) error {
	prev := p.current.Company
	if p.org > 0 {
		prev = p.current.Store
	}
	if prev == math.MaxInt64 {
		return ErrConflict
	}
	ref, err := p.sealReason(cmd, reason)
	if err != nil {
		return err
	}
	return p.appendVersion(cmd, ref, prev)
}

// appendVersion 追加新版本后同时登记变动和提示。
func (p *fieldPlan) appendVersion(cmd *ent.HcmCommand, ref, prev int64) error {
	if err := p.endEdition(prev); err != nil {
		return err
	}
	if err := p.insertEdition(cmd, ref, prev+1); err != nil {
		return err
	}
	// 通知和企业版本更新发生在同一事务。
	receipt := fieldAudit{Record: p.revision(cmd, prev+1), ReasonID: ref}
	if err := p.auditField(cmd, workLog{Before: prev, After: prev + 1, Receipt: receipt}); err != nil {
		return err
	}
	return p.notify(cmd)
}

// endEdition 作用域、原版和未关闭条件必须全部一致。
func (p *fieldPlan) endEdition(prev int64) error {
	if prev == 0 {
		return nil
	}
	scope := fp.OrgIDIsNil()
	if p.org > 0 {
		scope = fp.OrgID(int64(p.org))
	}
	n, err := p.Tx.HcmPerFieldPolicy.Update().Where(fp.TenantID(int64(p.Actor.TenantID)), fp.CompanyKey(p.company), scope,
		fp.Edition(prev), fp.EndedAtIsNil()).SetEndedAt(p.Now).AddVersion(1).Save(p.ctx)
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}

// insertEdition 保存完整设置，沿用版保留快照但生效值由读取时重取。
func (p *fieldPlan) insertEdition(cmd *ent.HcmCommand, ref, n int64) error {
	body, err := json.Marshal(p.next)
	if err != nil {
		return err
	}
	row := p.Tx.HcmPerFieldPolicy.Create().SetTenantID(cmd.TenantID).SetMemberID(int64(p.Actor.MembershipID)).
		SetActorKey(p.people[p.Actor.MembershipID]).SetBindingID(p.me.BindingID).SetCommandID(cmd.ID).SetReasonRef(ref).
		SetCompanyKey(p.company).SetEdition(n).SetMode(p.preview.Mode).SetMatrix(body)
	if p.org > 0 {
		row.SetOrgID(int64(p.org))
	}
	return row.Exec(p.ctx)
}

// revision 固定当时两版及差异，恢复后也可追溯。
func (p *fieldPlan) revision(cmd *ent.HcmCommand, n int64) *api.FieldRecord {
	r := &api.FieldRecord{CommandId: fmt.Sprint(cmd.ID), MemberId: p.Actor.MembershipID, Mode: p.preview.Mode,
		Differences: p.preview.Differences, Affected: p.preview.Affected, CompanyVersion: p.preview.CompanyVersion}
	if p.org == 0 {
		r.CompanyVersion = fmt.Sprint(n)
	} else {
		r.StoreVersion = fmt.Sprint(n)
	}
	return r
}

// noticeKey 仅供有同一绑定的现任负责人在服务端查询。
func (s *fieldSession) noticeKey(id uint32) string {
	return "fieldNotice:" + orgDigest(s.company, id, s.team.Members[id].BindingID)
}

// notify 只记同公司其他现任负责人的提示，不把原因或变更内容写入提示体。
func (s *fieldSession) notify(cmd *ent.HcmCommand) error {
	var rows []*ent.HcmEventCreate
	for id := range s.active {
		if id == s.Actor.MembershipID {
			continue
		}
		rows = append(rows, s.Tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(s.Actor.BookID).
			SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).SetEventCode("PER_FIELDS_NOTICE").SetActorKey(cmd.ActorKey).
			SetObjectKey(s.noticeKey(id)).SetOutcome("COMPLETED").SetDetails([]byte("{}")))
	}
	if len(rows) == 0 {
		return nil
	}
	return s.Tx.HcmEvent.CreateBulk(rows...).Exec(s.ctx)
}
