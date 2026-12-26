// 按份核对证件用途与归属。原件失效后不得转用旧图或再次保存新原文。
package directory

import "time"

// ResolutionFile 只含引用及已核结果，证据上游为原件核看、名册、变更及任职证明。
type ResolutionFile struct {
	ID          int64           // 档案
	Key         string          // 自然人
	Jobs        []ResolutionJob // 所有工作
	Document    int64           // 原证件用途引用
	ValidUntil  time.Time       // 原件使用或核实依据的最早截止
	Use         string          // 本次用途状态
	Authorized  bool            // 许可本次合拆查看
	Viewed      bool            // 已按原件逐件核看
	Correct     bool            // 已核为正确号码
	CurrentID   bool            // 已具有真实现职用途
	Verified    bool            // 经办已核归属
	Confirmed   bool            // 独立审批人已核该份证明
	Register    bool            // 已核名册
	History     bool            // 已核经历
	Marker      string          // 当面核对标记的结论
	LinkProof   bool            // 本人与原档差异有证明且已核清
	Changed     bool            // 证件发生变更
	ChangeProof bool            // 已核对变更证明
	Card        int64           // 在用整卡版
	CardBasis   string          // 同卡核验依据，禁止记录明文
}

// VerifyInPerson 仅在获权时调用 0019 的标记比对边界，不带出临时输入。
func (k ResolutionReview) VerifyInPerson(raw []byte, compare func(int64, []byte) string) ResolutionPlan {
	defer clear(raw)
	if state := k.gate(); state != "" {
		return ResolutionPlan{State: state}
	}
	if k.needsProof() {
		if len(raw) == 0 || compare == nil {
			return ResolutionPlan{State: k.supplement()}
		}
		k.From.Marker = compare(k.From.ID, raw)
		k.To.Marker = compare(k.To.ID, raw)
		clear(raw)
	}
	return k.Review()
}

// access 原件尚可用却无权查看的不得走补证通道。
func (f ResolutionFile) access() bool {
	return len(f.Jobs) > 0 && (f.Use != "AVAILABLE" || f.Authorized)
}

// needsProof 缺一份时就须将本次证件与两方分别比对。
func (k ResolutionReview) needsProof() bool {
	return k.From.Use != "AVAILABLE" || k.To.Use != "AVAILABLE"
}

// proofState 未查明原件状态不能按缺件办理。
func (k ResolutionReview) proofState() string {
	for _, f := range []ResolutionFile{k.From, k.To} {
		if !f.ValidUntil.IsZero() && !k.At.Before(f.ValidUntil) {
			return k.supplement()
		}
		if !f.Verified || k.Step != "DRAFT" && !f.Confirmed {
			return k.supplement()
		}
		// 缺一方可用原件须分别核验归属。
		if state := k.fileState(f); state != "" {
			return state
		}
		if k.needsProof() && !f.linked() {
			return k.supplement()
		}
	}
	return k.selection()
}

// fileState 可用时必须核看原件，受限用途只能走当面核证。
func (k ResolutionReview) fileState(f ResolutionFile) string {
	switch f.Use {
	case "AVAILABLE":
		if !f.Viewed || f.Document <= 0 {
			return k.supplement()
		}
	case "PURGED", "NEVER", "SEALED", "SETTLEMENT_ONLY":
	default:
		return "VERIFY"
	}
	return ""
}

// linked 缺标记、不符和证件变更分别补强，无法确认的原档不自动认领。
func (f ResolutionFile) linked() bool {
	if !f.Register || !f.History || f.Changed && !f.ChangeProof {
		return false
	}
	switch f.Marker {
	case "MATCH":
		return true
	case "MISSING", "MISMATCH":
		return f.LinkProof
	default:
		return false
	}
}

// supplement 已批尚未生效且旧尝试关闭，才可进入独立终止复核。
func (k ResolutionReview) supplement() string {
	switch k.Step {
	case "DRAFT":
		return "SUPPLEMENT"
	case "APPROVING":
		return "RETURN"
	case "APPROVED":
		if k.Result == "NOT_APPLIED" && k.Closed {
			return "TERMINATION_REVIEW"
		}
	}
	return "BLOCKED"
}

// selection 拆回不能重选号，合并只选有效且正确的原号。
func (k ResolutionReview) selection() string {
	if k.Kind == "SPLIT" && k.Selected == 0 {
		return ""
	}
	if k.Kind == "MERGE" {
		available := false // 仅合并记录须确认没有可选的正确原号。
		for _, f := range []ResolutionFile{k.From, k.To} {
			if f.Use == "AVAILABLE" && f.Correct {
				available = true
				if f.Document == k.Selected {
					return ""
				}
			}
		}
		if !available && k.Selected == 0 {
			return ""
		}
	}
	return "VERIFY"
}

// missingID 已离职档案的选择不能为现职新增用途。
func (k ResolutionReview) missingID() bool {
	active := false
	for _, f := range []ResolutionFile{k.From, k.To} {
		if !f.active() {
			continue
		}
		active = true
		// 核对所选原件有无当前工作的合法用途。
		valid := f.CurrentID && f.Use == "AVAILABLE" && f.Correct
		if k.Kind == "SPLIT" && !valid {
			return true
		}
		if k.Kind == "MERGE" && valid && f.Document == k.Selected {
			return false
		}
	}
	return k.Kind == "MERGE" && active
}
