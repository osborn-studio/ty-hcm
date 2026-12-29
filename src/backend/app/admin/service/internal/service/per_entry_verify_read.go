// 核验状态的展示投影只输出阶段、本人确认和逐项结论，不含资料原文与内部意见。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data"
	"slices"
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
	// 必核项按固定顺序展开，未核项照常展示待核。
	v.Items = append(v.Items, entryVerifyItems(st)...)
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
	case "SUBMITTED":
		return "本人已提交"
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

// reviewStore 普通状态回读不接触资料库。
func (s *Platform) reviewStore(w *directory.VerifyWork, purpose string) data.SecretRepo {
	if purpose == "" || s.Materials == nil {
		return data.SecretRepo{}
	}
	return s.Materials(w.Doc.TenantID)
}

// approvalPage 只从当前独立审批任务取得必看件和已核验项目，联系方式按项交付，禁止透传填写内容。
func approvalPage(ctx context.Context, w directory.Workflow, id int64) (*api.EntryVerificationView, error) {
	access, err := approvalOriginals(w)
	if err != nil {
		return nil, err
	}
	page, err := access.ApprovalPage(ctx, id)
	if err != nil {
		return nil, err
	}
	v := &api.EntryVerificationView{Target: verifyTargetView(page.State), Stage: page.State.Stage, Mode: page.State.Mode,
		Confirmation: confirmationLabel(page.State), ProxyReason: page.Reason}
	approvalIdentity(v, page.Values)
	// 附件只显示已核验，不返回原件、代次、人员或核验依据。
	for _, key := range page.VerifiedAttachments {
		v.Items = append(v.Items, &api.EntryVerifyItemView{Item: key, State: "PASSED"})
	}
	return withOriginals(v, page), nil
}

// approvalIdentity 只投影选中审批授权实际解封的字段，避免转发核验专用值。
func approvalIdentity(v *api.EntryVerificationView, values map[string]string) {
	if name, ok := values["name"]; ok {
		v.EmployeeName = &name
	}
	if phone, ok := values["phone"]; ok {
		v.Phone = &phone
	}
	if number, ok := values["identity.number"]; ok {
		v.IdentityNumber = &number
	}
	if kind, ok := values["identity.kind"]; ok {
		v.IdentityKind = &kind
	}
}

// entryReviewView 普通回读保持状态投影，明示用途才有对应字段。
func entryReviewView(page directory.EntryReviewPage) (*api.EntryVerificationView, error) {
	if page.DetailsOnly {
		return entryDetailView(page), nil
	}
	v := verificationView(page.State)
	v.Values, v.Disputed, v.Checked = page.Values, page.Disputed, page.Checked
	// 展示和提交共用提示码，已核的人工结论保持原值。
	for _, item := range v.Items {
		field, ok := directory.VerifyPhotoField(item.Item)
		if result, found := page.Readings[field]; ok && found {
			code, err := checkReading(field, result)
			if err != nil {
				return nil, err
			}
			item.RecognitionHint = code
			attachReading(v, item, page.Recognized[field])
		}
	}
	// 只调整疑项优先级，同级沿用原表单顺序。
	slices.SortStableFunc(v.Items, func(a, b *api.EntryVerifyItemView) int {
		return readingPriority(b) - readingPriority(a)
	})
	return withOriginals(v, page), nil
}

// readingPriority 待核疑项排在前面，其余项沿用表单顺序。
func readingPriority(item *api.EntryVerifyItemView) int {
	switch item.RecognitionHint {
	case "DIFFERENCE", "BLURRED", "UNNAMED", "EXPIRED":
		if item.State == "PENDING" {
			return 1
		}
	}
	return 0
}

// withOriginals 只给出核准槽位及在用资产版，不暴露密文、路径或用途标识。
func withOriginals(v *api.EntryVerificationView, page directory.EntryReviewPage) *api.EntryVerificationView {
	applyReviewInfo(v, page.Page)
	seq := map[string]int32{}
	for _, file := range page.Files {
		seq[file.Category]++
		v.Originals = append(v.Originals, &api.EntryOriginalRef{AssetId: strconv.FormatInt(file.ID, 10), Edition: strconv.FormatInt(file.Edition, 10), Category: file.Category, Sequence: seq[file.Category]})
	}
	return v
}

// attachReading 机器提示不代替人工结论，原文仅给核验页。
func attachReading(v *api.EntryVerificationView, item *api.EntryVerifyItemView, text string) {
	if item.RecognitionHint == "MANUAL" {
		message := "请人工核对"
		v.RecognitionMessage = &message
	}
	if text != "" {
		if v.RecognizedValues == nil {
			v.RecognizedValues = map[string]string{}
		}
		v.RecognizedValues[item.Item] = text
	}
}

// arrivalPage 仅交付查验身份、证件、用工安排和本人确认结果。
func arrivalPage(ctx context.Context, w directory.Workflow, id int64) (*api.EntryVerificationView, error) {
	page, err := w.ArrivalPage(ctx, id)
	if err != nil {
		return nil, err
	}
	st := page.State
	v := &api.EntryVerificationView{Target: verifyTargetView(st), Stage: st.Stage, Mode: st.Mode, Values: page.Values, Confirmation: confirmationLabel(st)}
	return withOriginals(v, page), nil
}
