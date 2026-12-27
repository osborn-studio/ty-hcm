// 仅在能够从办理原件证明无交集时排除依赖。组织变更不受政策作用域限制。
package directory

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// clearForChange 必须先核实当前修订和真实业务账套，不能用串账或历史修订证明无关。
func (x docketRefs) clearForChange(d *ent.HcmPerDocket) bool {
	c, r := x.roots[d.CaseID], x.versions[d.RevisionID]
	if docketFinished(d, c, r, x.actions[d.RevisionID]) {
		return true
	}
	if x.policy == nil || !docketRevisionMatches(d, c, r) || c.CompanyKey != d.CompanyKey || !docketKind(r.FormKey, d.Kind) {
		return false
	}
	// 他账原单的待办不能占用本账政策，实际已预占资源仍由额度依赖另核。
	if d.BookID > 0 && !slices.Contains(x.policy.Books, d.BookID) {
		return true
	}
	var p approvalPayload
	if json.Unmarshal(r.Payload, &p) != nil || !p.matchesPolicyDocket(d) {
		return false
	}
	return !x.policyApplies(r, p, d.EffectiveOn)
}

// matchesPolicyDocket 接收侧即使与原单同店，也必须按真实接收雇主查。缺少原件不得猜测归属。
func (p approvalPayload) matchesPolicyDocket(d *ent.HcmPerDocket) bool {
	if p.Store != fmt.Sprint(d.OrgID) || p.Data.GetEmployerKey() != d.CompanyKey || d.CompanyKey == "" {
		return false
	}
	if target := p.Term.OtherSide(); target != nil {
		return d.OtherOrgID != nil && target.Store == fmt.Sprint(*d.OtherOrgID)
	}
	return d.OtherOrgID == nil
}

// policyApplies 核验登记和已批预约共用一份判据。原店、接收店和同店换岗两侧分别比对。
func (x personnelImpact) policyApplies(r *ent.HcmRevision, p approvalPayload, day *time.Time) bool {
	if r.BookID <= 0 || p.Data == nil || p.form() != r.FormKey {
		return true
	}
	if !slices.Contains(x.policy.Books, r.BookID) || x.outsidePeriod(p, day) {
		return false
	}
	if p.Term != nil && (p.Term.Company != p.Data.GetEmployerKey() || p.Term.Store != p.Store) {
		return true
	}
	// 调动及额外任职的批准岗位取冻结的接收原件，不能直接套用原店的公司和岗位。
	if x.usesPolicy(p.sourceSide()) {
		return true
	}
	if p.Term == nil || p.Term.Target == nil {
		return r.FormKey == "transfer" || r.FormKey == "secondment"
	}
	t := p.Term.Target
	return x.usesPolicy(policySide{t.Company, t.Store, t.Position, t.Quota})
}

// policySide 实际业务一侧的原始键，不用名称或登录人任职代替。
type policySide struct {
	company string // 实际雇主
	store   string // 主店或接收店
	post    string // 岗位编码
	quota   string // 企业内额度
}

// sourceSide 转出岗位取转出前的实际任职，不能用接收岗位排除原店的依赖。
func (p approvalPayload) sourceSide() policySide {
	s := policySide{p.Data.GetEmployerKey(), p.Store, p.Data.GetPositionKey(), p.Data.GetQuotaKey()}
	if old := p.TransferFrom; old != nil {
		if old.Company != s.company || old.Store != s.store {
			return policySide{}
		}
		s.post, s.quota = old.Position, old.Quota
	}
	return s
}

// usesPolicy 企业额度相同仍占用同一资源，其他雇主或明确不同的岗位才可排除。
func (x personnelImpact) usesPolicy(s policySide) bool {
	id, err := per.RecordID(s.store)
	if err != nil {
		return true
	}
	if !slices.Contains(x.units, id) {
		return false
	}
	// 同店已知共用额度时不得借另一家公司或岗位名绕过占用核对。
	q := x.policy
	if s.company == "" || q.Quota != "" && q.Quota == s.quota {
		return true
	}
	if s.company != q.Company && s.company != q.Employer {
		return false
	}
	return q.Position == "" || s.post == "" || s.post == q.Position
}

// outsidePeriod 采用半开区间。缺确切日期或离职原止日时不据此放行，早于起日的开放任职仍可能相交。
func (x personnelImpact) outsidePeriod(p approvalPayload, day *time.Time) bool {
	if day == nil || day.IsZero() || day.Format(time.DateOnly) != p.Data.GetArrivalDate() {
		return false
	}
	// 只用业务已确定的末日。额外任职按支援、兼岗的原算法转为排他上界。
	w := perstore.ExecutionPeriods{Business: "ENTRY", From: *day}
	if p.Term != nil {
		w.Business = "MOVE"
		if p.Term.Axis == "TRANSFER" {
			w.Business = "TRANSFER"
		}
	}
	if executionDates(&w, p.Term, nil) != nil {
		return false
	}
	return x.policy.Until != nil && !w.From.Before(*x.policy.Until) || w.Until != nil && !w.Until.After(x.policy.From)
}
