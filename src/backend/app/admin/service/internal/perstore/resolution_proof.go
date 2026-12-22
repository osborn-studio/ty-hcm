// 更正原件不能预填实际影响清单或后台人员键。
package perstore

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
)

// ResolutionProof 由批准来源确定方向，实际归属由服务端逐项填充。
type ResolutionProof struct {
	From     string   `json:"from"`               // 变更前永久号
	To       string   `json:"to"`                 // 变更后永久号
	OldStaff string   `json:"oldStaff,omitempty"` // 原工号
	NewStaff string   `json:"newStaff,omitempty"` // 新工号
	Proof    string   `json:"proof"`              // 核验依据
	Prior    string   `json:"prior,omitempty"`    // 合并修订号
	Sealed   []string `json:"sealed,omitempty"`   // 只交接的封存引用
	// 以下仅来自锁内回读。
	FromKey string             `json:"fromKey,omitempty"` // 旧自然人
	ToKey   string             `json:"toKey,omitempty"`   // 新自然人
	Impact  []ResolutionImpact `json:"impact,omitempty"`  // 待逐项核准的差异
}

// ResolutionImpact 保存原始对象位置及其批准归属。
type ResolutionImpact struct {
	Kind, Key     string // 对象类型、原始引用
	Before, After string // 归属依据
	Old, New      string // 获权可见的历史号与现号
}

// Receipt 只回传经办范围内的对照项，核验标识与证件值不投影。
func (r *ResolutionProof) Receipt() []*api.PersonnelResolutionItem {
	out := make([]*api.PersonnelResolutionItem, 0, len(r.Impact))
	for _, i := range r.Impact {
		out = append(out, &api.PersonnelResolutionItem{TargetType: i.Kind, TargetKey: i.Key, BeforeRef: i.Before, AfterRef: i.After, OriginalNumber: i.Old, CorrectedNumber: i.New})
	}
	return out
}

// valid 原件不得越轴指定影响范围或自行声明绑定变化。
func (r *ResolutionProof) valid(kind string) bool {
	if !per.TermReference(r.Proof) || !keys(r.From, r.To) || r.FromKey != "" || r.ToKey != "" || r.Impact != nil {
		return false
	}
	if kind == "NUMBER" {
		return r.From == r.To && r.OldStaff != r.NewStaff && keys(r.OldStaff, r.NewStaff) && r.Prior == "" && r.Sealed == nil
	}
	// 仅拆分可引用原始合并号。
	if r.From == r.To || r.OldStaff != "" || r.NewStaff != "" || len(r.Sealed) > 100 {
		return false
	}
	if kind == "SPLIT" {
		if _, err := per.RecordID(r.Prior); err != nil {
			return false
		}
	} else if kind != "MERGE" || r.Prior != "" {
		return false
	}
	return uniqueSealed(r.Sealed)
}

// uniqueSealed 同一封存事实只允许生成一张交接。
func uniqueSealed(keys []string) bool {
	seen := map[string]bool{}
	for _, k := range keys {
		if !per.TermReference(k) || seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}
