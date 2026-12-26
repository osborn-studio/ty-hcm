// 原件核看集合按原单、修订、任务、候选来源和资料范围逐件核对。
package perstore

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// ApprovalRead 由已在企业锁内核权的审批或原件读取入口装配，不用于接口入参。
type ApprovalRead struct {
	Docket  *ent.HcmPerDocket   // 当前受理修订。
	Task    *ent.HcmTask        // 活动步骤。
	Pool    *ent.HcmPerTaskPool // 实际人对应的一份有效来源。
	UserID  int64               // 当前实办账号。
	Company int64               // 公司资料版。
	Store   int64               // 门店独立或恢复沿用版。
	ReadKey string              // 单件一次传送的随机编号，不参与集合摘要。
}

// documentKind 由已核登记确定证件类型，未明确其他证件时不能放宽两面要求。
func documentKind(d *ent.HcmPerDocket) string {
	var form struct {
		Kind string `json:"identity.kind"` // 原单核实后的证件类别。
	}
	if json.Unmarshal(d.Form, &form) != nil {
		return ""
	}
	if form.Kind == "" {
		return "ID_CARD"
	}
	return form.Kind
}

// Available 本次审批的同一证件类型必须具备完整材料。
func (o *ApprovalOriginals) Available(d *ent.HcmPerDocket) bool {
	if o == nil || o.invalid || len(o.Pieces) == 0 {
		return false
	}
	var front, back, both bool
	for _, p := range o.Pieces {
		if p.CaseID != d.CaseID {
			return false
		}
		front = front || p.Category == "ID_FRONT"
		back = back || p.Category == "ID_BACK"
		both = both || p.Category == "ID_BOTH"
	}
	switch documentKind(d) {
	case "ID_CARD":
		return both || front && back
	case "PASSPORT", "OTHER":
		return front
	}
	return false
}

// Digests 同一来源下绑定双方身份与授权版本、两级资料版及有序原件版本。
func (r ApprovalRead) Digests(o *ApprovalOriginals) (string, string) {
	d, a, p := r.Docket, r.Task, r.Pool
	if d == nil || a == nil || p == nil || !o.Available(d) || a.RevisionID != d.RevisionID || p.TaskID == nil || *p.TaskID != a.ID ||
		a.Generation != p.Generation || a.State != "OPEN" || !a.PoolMode || p.ClosedAt != nil || r.Company <= 0 || r.UserID <= 0 {
		return "", ""
	}
	// 资料版、委托或绑定更新均需要重新核看。
	raw, err := json.Marshal([]any{"APPROVAL", d.TenantID, d.BookID, d.CaseID, d.RevisionID, d.CompanyKey, d.OrgID,
		r.UserID, r.Company, r.Store, p.ID, p.Version, p.BindingID, p.ActorKey, p.PrincipalKey, p.SourceKey, p.BasisDigest})
	if err != nil {
		return "", ""
	}
	scope := digest(raw)
	raw, err = json.Marshal([]any{scope, a.ID, a.Version, a.Generation, a.StepNo, documentKind(d), o.Pieces})
	if err != nil {
		return "", ""
	}
	return scope, digest(raw)
}

// Viewed 逐件对齐同一次读取的三个阶段，传输失败或混用另一读取凭据一律无效。
func (r ApprovalRead) Viewed(o *ApprovalOriginals) (string, bool) {
	scope, set := r.Digests(o)
	if set == "" {
		return "", false
	}
	for _, piece := range o.Pieces {
		if !r.complete(o.logs[r.Pool.ID], piece, scope, set) {
			return set, false
		}
	}
	return set, true
}

// complete 读取按追加顺序核实，任何失败或阶段顺序错误均使该次读取失效。
func (r ApprovalRead) complete(rows []*ent.HcmPerViewLog, p ApprovalPiece, scope, set string) bool {
	phases := map[string]int{}
	for _, v := range rows {
		if v.ScopeDigest != scope || v.SetDigest == nil || *v.SetDigest != set || v.ReadKey == "" || !r.matches(v, p) {
			continue
		}
		phases[v.ReadKey] = nextReadPhase(phases[v.ReadKey], v.Phase)
	}
	for _, n := range phases {
		if n == 3 {
			return true
		}
	}
	return false
}

// nextReadPhase 非法序列不能靠补一条后续记录修复。
func nextReadPhase(n int, phase string) int {
	if n == 0 && phase == "AUTHORIZED" || n == 1 && phase == "DELIVERED" || n == 2 && phase == "CONFIRMED" {
		return n + 1
	}
	return -1
}

// matches 企业、账套、修订、目的与实际账号已由查询限定，其余位置按件核准。
func (r ApprovalRead) matches(v *ent.HcmPerViewLog, p ApprovalPiece) bool {
	return v.BindingID == r.Pool.BindingID && v.CaseID != nil && *v.CaseID == r.Docket.CaseID &&
		v.TaskID != nil && *v.TaskID == r.Task.ID && v.Generation != nil && *v.Generation == r.Task.Generation &&
		v.AssetID != nil && *v.AssetID == p.AssetID && v.SecretID == p.SecretID
}
