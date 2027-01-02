// 双根合拆按真实参与人、当前范围和原归属清单复验，不直接开放写入口。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ResolutionReview 调用方在同一企业锁内装入原修订和双方现况。
type ResolutionReview struct {
	Tenant     int64                   // 企业
	Book       int64                   // 办理账套，允许原工作分属不同公司
	Kind       string                  // 合并或拆回
	Step       string                  // 送审前、审批中或执行
	Result     string                  // 已批执行结果，未知只能查回
	Closed     bool                    // 旧尝试已确认关闭
	At         time.Time               // 当前核查时刻
	From       ResolutionFile          // 转出归属
	To         ResolutionFile          // 接受归属
	Selected   int64                   // 已选正确原号引用，零为仅归属
	Maker      per.ProfileGrant        // 当前经办或提交人的完整授权
	Submission ResolutionArchive       // 只读原修订提交记录
	Approver   per.ProfileGrant        // 当前实际审批人，已批准不得替换
	Archive    per.ApprovalArchive     // 只读原修订批准记录
	Handlers   []string                // 历次经办及代理
	Aliases    map[string]string       // 已核准归属
	clearance  resolutionGate          // 同一事务内原单、两方工作、管理交接和在办核实
	History    []*ent.HcmPerResolution // 本修订逐项去向
	Prior      []*ent.HcmPerResolution // 拆回时原合并清单
	Original   []ResolutionTrace       // 合并时的资料归属证据
	Traces     []ResolutionTrace       // 当前核准的资料去向
	Changed    bool                    // 合并后核准过换卡，拆开时两边各用各的
}

// ResolutionPlan 核准后只切换归属和合法用途，账号须另核绑定。
type ResolutionPlan struct {
	BlockingRevision int64            `json:"-"` // 在办冲突或生效记录的修订，展示前须另核该单可见性。
	State            string           // 本次检查结果
	CompanyOwners    map[string]int64 // 公司现用号的原始号主记录
	Card             int64            // 在用整卡版本
	MissingID        bool             // 在职缺合法现值须另审
	RevokeAccess     bool             // 撤销受影响身份的旧授权、委托和会话
	CorrectionOnly   bool             // 工资和考勤只可追加更正
	CardCheck        bool             `json:",omitempty"` // 拆开后须核对两边的工资卡，旧凭据没有此项。
}

// Review 仅依据已经核准的当前材料，不从旧原文推定确证。
func (k ResolutionReview) Review() ResolutionPlan {
	if state := k.gate(); state != "" {
		return ResolutionPlan{State: state}
	}
	if state := k.proofState(); state != "" {
		return ResolutionPlan{State: state}
	}
	// 公司主号及在用卡不能通过归并随意替换。
	owners, state := k.owners()
	if state != "" {
		return ResolutionPlan{State: state}
	}
	card, ok := k.currentCard()
	if !ok || !k.traceable(card) {
		return ResolutionPlan{State: "BLOCKED"}
	}
	return ResolutionPlan{State: "READY", CompanyOwners: owners, Card: card, MissingID: k.missingID(), RevokeAccess: true, CorrectionOnly: true, CardCheck: k.Changed}
}

// gate 先查办理结果，再核范围，避免向失权用户指出哪份材料有问题。
func (k ResolutionReview) gate() string {
	if state := k.currentResult(); state != "" {
		return state
	}
	if !k.authorized() {
		if k.Step == "APPROVED" {
			return "BLOCKED"
		}
		return "TRANSFER"
	}
	if !k.validPair() || k.Step == "APPROVED" && !k.originalApprover() {
		return "BLOCKED"
	}
	return ""
}

// originalApprover 凭已核清单的修订定位批准回执，合并和拆回各验各的。
func (k ResolutionReview) originalApprover() bool {
	key := per.ApprovalKey{Tenant: k.Tenant, Book: k.Book, Revision: k.History[0].RevisionID, Kind: k.Kind}
	return key.Matches(k.Archive, k.Approver)
}

// currentResult 结果未知或已有事实时不得尝试重新执行。
func (k ResolutionReview) currentResult() string {
	switch k.Step {
	case "DRAFT", "APPROVING":
	case "APPROVED":
		if k.Result == "UNKNOWN" {
			return "QUERY"
		}
		// 已办成只保留原归属和结果。
		if k.Result == "APPLIED" {
			return "KEEP"
		}
		if k.Result != "NOT_APPLIED" && k.Result != "PENDING" {
			return "BLOCKED"
		}
	default:
		return "BLOCKED"
	}
	return ""
}

// authorized 两方分别覆盖完整工作，公司或代理授权不能拼接。
func (k ResolutionReview) authorized() bool {
	if !k.From.access() || !k.To.access() {
		return false
	}
	parties := []string{k.From.Key, k.To.Key}
	works := append(k.From.workIDs(), k.To.workIDs()...)
	if !k.Maker.Covers(k.Kind, works) || !k.Maker.Independent(k.Aliases, parties) {
		return false
	}
	// 送审时先查经办，审批开始后另验实际审批人。
	if k.Step == "DRAFT" {
		return true
	}
	return k.originalMaker() && k.approverEligible(parties, works)
}

// approverEligible 历任经办和本次提交的实际人、委托人均不得审批。
func (k ResolutionReview) approverEligible(parties []string, works []int64) bool {
	excluded := append(parties, k.Handlers...)
	excluded = append(excluded, k.Maker.Actor)
	if k.Maker.Principal != "" {
		excluded = append(excluded, k.Maker.Principal)
	}
	return k.Approver.Covers("APPROVE_"+k.Kind, works) && k.Approver.Independent(k.Aliases, excluded)
}

// validPair 首批禁止二次合并，拆回必须逐项反向接续原清单。
func (k ResolutionReview) validPair() bool {
	if k.clearance != clearPair || k.At.IsZero() || k.From.ID == k.To.ID {
		return false
	}
	if _, err := perstore.ResolutionAliases(k.Aliases, k.From.Key, k.To.Key, k.Kind); err != nil {
		return false
	}
	// 已有另一份档案指向其中一方也属于再次合并。
	for key, root := range k.Aliases {
		if k.Kind == "SPLIT" && key == k.To.Key {
			continue
		}
		if root == k.From.Key || root == k.To.Key {
			return false
		}
	}
	return k.historyMatches()
}

// historyMatches 合拆方向和两方原号必须与已核准清单一致。
func (k ResolutionReview) historyMatches() bool {
	if perstore.CheckResolutionHistory(k.History, k.Prior) != nil {
		return false
	}
	h := k.History[0]
	return h.TenantID == k.Tenant && h.BookID == k.Book && h.Kind == k.Kind &&
		*h.OldPersonID == k.From.ID && *h.NewPersonID == k.To.ID
}

// ResolutionSubmission 保存提交时冻结的实际经办、委托双方和授权依据。
type ResolutionSubmission struct {
	Key   per.ApprovalKey  // 原企业、办理账套、修订及合拆方向
	ID    int64            // 提交记录
	Grant per.ProfileGrant // 提交时经办授权
}

// ResolutionArchive 在办理事务中从原修订读取实际提交，不能拿当前经办回填。
type ResolutionArchive interface {
	// ReadSubmission 只按原修订读取已保存的提交证据。
	ReadSubmission(per.ApprovalKey) (ResolutionSubmission, error)
}

// originalMaker 每次审批、办理和重试都重读原提交，缺失或换绑不能继续。
func (k ResolutionReview) originalMaker() bool {
	if k.Submission == nil || k.Tenant <= 0 || k.Book <= 0 || len(k.History) == 0 || k.History[0] == nil || k.History[0].RevisionID <= 0 {
		return false
	}
	h := k.History[0]
	if h.TenantID != k.Tenant || h.BookID != k.Book || h.Kind != k.Kind {
		return false
	}
	// 提交和批准独立取证，不能借用另一个修订的经办。
	key := per.ApprovalKey{Tenant: k.Tenant, Book: k.Book, Revision: h.RevisionID, Kind: k.Kind}
	old, err := k.Submission.ReadSubmission(key)
	return err == nil && old.ID > 0 && old.Key == key && old.Grant.SameAuthority(k.Maker)
}
