// 核准清单覆盖全部交接范围，按项保留不适用依据及付款回执。
package perstore

import (
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ExitItem 原件使用清单内从一开始的行序号关联已单发项目。
type ExitItem struct {
	Kind    string `json:"kind"`              // 交接类别
	Item    string `json:"item"`              // 来源项目
	Period  string `json:"period"`            // 所属月份
	Owner   string `json:"owner"`             // 责任队列
	Proof   string `json:"proof"`             // 核准依据
	State   string `json:"state"`             // 待处理、待核或不适用
	Receipt string `json:"receipt,omitempty"` // 已单发回执
	Prior   int64  `json:"prior,omitempty"`   // 补差对应行
}

// exitFields 按末日计算截止，禁止在离职中夹带新任职或待遇。
func (p TermProof) exitFields() bool {
	span, err := per.BusinessPeriod(p.Last, p.Last)
	if err != nil || span.Until != p.Day || !per.TermReference(p.Value) || p.Target != nil || p.ParentSegment != "" || p.ParentOccupancy != "" || p.Share != "" || p.Amount != "" {
		return false
	}
	if len(p.Items) == 0 || len(p.Items) > 500 {
		return false
	}
	rows := make([]*ent.HcmPerHandoff, len(p.Items))
	seen := map[string]bool{}
	// 所有清单行均有责任人及独立依据。
	for i, item := range p.Items {
		if !item.valid() {
			return false
		}
		rows[i] = item.checkRow(int64(i + 1))
		seen[item.Kind] = true
	}
	return exitComplete(seen) && CheckExitItems(rows) == nil
}

// exitComplete 不使用单发记录代替其他费用及争议的核查。
func exitComplete(seen map[string]bool) bool {
	for _, kind := range []string{"SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "DISPUTE", "SECONDMENT", "SETTLEMENT"} {
		if !seen[kind] {
			return false
		}
	}
	return true
}

// valid 不明回执只能留在核验中。阻断项必须先处理。
func (i ExitItem) valid() bool {
	_, err := per.MonthPeriod(i.Period)
	if err != nil || !keys(i.Owner, i.Item, i.Proof) || len(i.Owner) > 64 || len(i.Item) > 128 || len(i.Proof) > 128 {
		return false
	}
	switch i.Kind {
	case "PAID":
		return i.State == "CONFIRMED" && i.Prior == 0 && per.TermReference(i.Receipt)
	// 补差保留独立待核状态。
	case "ADJUST":
		return i.Prior > 0 && i.Receipt == "" && (i.State == "PENDING" || i.State == "CHECKING")
	case "SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "DISPUTE", "SECONDMENT", "SETTLEMENT":
		return i.Prior == 0 && i.Receipt == "" && (i.State == "PENDING" || i.State == "CHECKING" || i.State == "MANUAL" || i.State == "NOT_APPLICABLE")
	}
	return false
}

// checkRow 仅供内存校验，保存时由实际回写的主键替换行号。
func (i ExitItem) checkRow(id int64) *ent.HcmPerHandoff {
	return &ent.HcmPerHandoff{ID: id, Kind: i.Kind, SourceItem: i.Item, PeriodKey: i.Period, State: i.State, ReceiptRef: &i.Receipt, PriorID: &i.Prior}
}

// FollowupKeys 只接受逐日版本的持久行号。旧月件继续按原清单行号核验。
func FollowupKeys(id int64) (string, string, error) {
	if id <= 0 {
		return "", "", roles.ErrInvalid
	}
	n := strconv.FormatInt(id, 10)
	return "FR7." + n, "PF7." + n, nil
}
