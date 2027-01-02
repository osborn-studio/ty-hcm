// 只核对初始账套的业务映射，不能通过开通申请扩大已有核算范围。
package provision

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
)

// mapRoot 同一原始组织已获得完全一致的长期映射时保留原记录和证据。
func (s *opening) mapRoot(ctx context.Context) error {
	r, purpose := s.result, s.in.purpose()
	rows, err := s.tx.HcmBookOrg.Query().Where(hcmbookorg.BookID(r.InitialBookID)).All(ctx)
	if err != nil {
		return err
	}
	// 任何历史歧义均由核准人复查，不能根据部分匹配新增映射。
	if len(rows) != 0 {
		m := rows[0]
		if len(rows) != 1 || m.TenantID != r.TenantID || m.OrgID != r.RootOrgID || m.Purpose != purpose ||
			m.Business != "HR" || !m.IncludeChildren || m.ValidFrom.After(s.now) || m.ValidUntil != nil {
			return ErrReview
		}
		return nil
	}
	return s.tx.HcmBookOrg.Create().SetTenantID(r.TenantID).SetBookID(r.InitialBookID).SetOrgID(r.RootOrgID).
		SetPurpose(purpose).SetBusiness("HR").SetIncludeChildren(true).SetValidFrom(s.mappingStart()).SetEvidence(s.in.Evidence).Exec(ctx)
}

// mappingStart 与首管同用核准的起点。规则按业务日零时核对映射，从点确认的时刻算起，当天就录不了规则。
func (s *opening) mappingStart() time.Time {
	// 接管已有账套的申请不带起止时间，仍从办理时刻算起。
	if s.in.From.IsZero() {
		return s.now
	}
	return s.in.From
}

// purpose 单体直接核算，集团汇总不重复登记主核算。
func (in Input) purpose() string {
	if in.Kind == "SINGLE" {
		return "PRIMARY"
	}
	return "SUMMARY"
}
