// 核验状态的展示投影只输出阶段、本人确认和逐项结论，不含资料原文与内部意见。
package service

import (
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// verificationView 按受控顺序投影当前核验状态。
func verificationView(st directory.VerifyState) *api.EntryVerificationView {
	v := &api.EntryVerificationView{Target: verifyTargetView(st), Stage: st.Stage, Mode: st.Mode,
		Confirmation: confirmationLabel(st), Dispute: disputeState(st.Person)}
	for _, item := range entryVerifyItems(st) {
		v.Items = append(v.Items, item)
	}
	return v
}

// verifyTargetView 四个编号一律十进制字符串，不写回前导零。
func verifyTargetView(st directory.VerifyState) *api.EntryVerifyTarget {
	return &api.EntryVerifyTarget{CaseId: strconv.FormatInt(st.Case, 10), RevisionId: strconv.FormatInt(st.Revision, 10),
		Version: strconv.FormatInt(st.Version, 10), FillEpoch: strconv.FormatInt(st.Epoch, 10)}
}

// confirmationLabel 与送审时的展示口径一致，未确认也如实显示。
func confirmationLabel(st directory.VerifyState) string {
	switch st.Person.Response {
	case "CONFIRMED":
		return "本人已确认"
	case "WITNESSED":
		return "已当面核对"
	case "DISPUTED", "UPHELD", "CORRECTED", "REOPEN":
		return "本人说有误"
	default:
		return "本人未确认"
	}
}

// disputeState 只区分待核实、已核实待认可和须重开三步。
func disputeState(p directory.VerifyPerson) string {
	switch p.Response {
	case "DISPUTED":
		return "CHECK"
	case "UPHELD", "CORRECTED":
		return "ACCEPT"
	case "REOPEN":
		return "REOPEN"
	default:
		return ""
	}
}

// entryVerifyItems 按必核项的固定顺序输出，未核项标为待核。
func entryVerifyItems(st directory.VerifyState) []*api.EntryVerifyItemView {
	keys := per.EntryReviewItems(st.Registration, st.Materials)
	out := make([]*api.EntryVerifyItemView, 0, len(keys))
	for _, key := range keys {
		out = append(out, verifyItemView(st, key, conclusionOf(st, key)))
	}
	return out
}

// conclusionOf 取当前代次的结论，旧代或未核项返回空。
func conclusionOf(st directory.VerifyState, key string) directory.VerifyConclusion {
	for _, r := range st.Results {
		if r.Item == key && r.Generation == st.Generations[key] {
			return r
		}
	}
	return directory.VerifyConclusion{}
}

// verifyItemView 单项只给状态、结论时刻和人工标记，说明另行按权解封。
func verifyItemView(st directory.VerifyState, key string, c directory.VerifyConclusion) *api.EntryVerifyItemView {
	view := &api.EntryVerifyItemView{Item: key, Generation: st.Generations[key], State: verifyItemState(c)}
	if c.Item == "" {
		return view
	}
	view.Verdict, view.Manual, view.DecidedAt = verifyVerdict(c), true, c.At.UTC().Format(time.RFC3339)
	return view
}

// verifyItemState 未出结论为待核，通过和退回按已落库结论。
func verifyItemState(c directory.VerifyConclusion) string {
	switch {
	case c.Item == "":
		return "PENDING"
	case c.Pass:
		return "PASSED"
	default:
		return "RETURNED"
	}
}

// verifyVerdict 只有人工核实过的项才有结论文字。
func verifyVerdict(c directory.VerifyConclusion) string {
	if c.Pass {
		return "CONFIRMED"
	}
	return "RETURNED"
}
