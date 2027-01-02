// PersonnelVerify 的 HTTP 入口：代录、逐项核验、当面核对、状态回读及审批原件核看。
// 各动作先核原始输入，再进入审批域的企业锁；未装配的核验依赖按依赖缺失返回。
package service

import (
	"context"
	"errors"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// errVerifyDependency 核验类依赖尚未装配或本单当前不可核验，对外按依赖缺失处理。
var errVerifyDependency = errors.New("核验条件已变化，请重新核对")

// SwitchEntryProxy 待填写或待补交时切换填写方，改为代录须写明原因。
func (s *Platform) SwitchEntryProxy(ctx context.Context, q *api.EntryProxySwitchRequest) (*api.EntryVerifyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerifyReceipt, error) {
		if !proxySwitchInput(q) {
			return nil, roles.ErrInvalid
		}
		action := "TO_SELF"
		if q.GetProxy() {
			action = "TO_PROXY"
		}
		in := ProxyInput{Action: action, Reason: proxyReason(q.GetReason())}
		return s.runEntryProxy(ctx, w, proxyCall{target: q.GetTarget(), request: q.GetRequestId(), input: in})
	})
}

// proxySwitchInput 原因只在改为代录时出现，类别为封闭集合，其他类别必须写明说明。
func proxySwitchInput(q *api.EntryProxySwitchRequest) bool {
	if _, err := directory.ParseVerifyTarget(q.GetTarget()); err != nil {
		return false
	}
	r := q.GetReason()
	if !q.GetProxy() {
		return r == nil
	}
	return r != nil && proxyReasonKind(r.GetKind()) && (r.GetKind() == "OTHER") == (r.GetDetail() != "")
}

// proxyReasonKind 代录原因只接受三个已批准类别。
func proxyReasonKind(kind string) bool {
	return kind == "NO_COMPUTER" || kind == "NO_LOGIN" || kind == "OTHER"
}

// SaveEntryProxy 代录保存或提交，只带明示修改的字段和已核的只读项。
func (s *Platform) SaveEntryProxy(ctx context.Context, q *api.EntryProxySaveRequest) (*api.EntryVerifyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerifyReceipt, error) {
		if !proxySaveInput(q) {
			return nil, roles.ErrInvalid
		}
		action := "PROXY_SAVE"
		if q.GetSubmit() {
			action = "PROXY_SUBMIT"
		}
		in := ProxyInput{Action: action, Mask: q.GetUpdateMask(), Values: q.GetValues(), Checked: q.GetChecked(), Correction: q.GetCorrectionReason()}
		return s.runEntryProxy(ctx, w, proxyCall{target: q.GetTarget(), request: q.GetRequestId(), input: in})
	})
}

// proxySaveInput 保存必须带实际变更，提交可只带只读确认。
func proxySaveInput(q *api.EntryProxySaveRequest) bool {
	if _, err := directory.ParseVerifyTarget(q.GetTarget()); err != nil {
		return false
	}
	// 掩码与值一一对应，保存不能夹带提交以外的确认。
	for key := range q.GetValues() {
		if !proxyMasked(q, key) {
			return false
		}
	}
	if q.GetCorrectionReason() != "" {
		if _, ok := per.ProfileText(q.GetCorrectionReason(), 500); !ok {
			return false
		}
	}
	return len(q.GetUpdateMask()) == len(q.GetValues()) && (q.GetSubmit() || len(q.GetUpdateMask()) > 0 && len(q.GetChecked()) == 0)
}

// proxyMasked 掩码无重复且值只在掩码内。
func proxyMasked(q *api.EntryProxySaveRequest, key string) bool {
	seen := 0
	for _, field := range q.GetUpdateMask() {
		if field == key {
			seen++
		}
	}
	return seen == 1
}

// ViewEntryMaterial 核验用查看原件，授准、传送和展示各留一条记录。
func (s *Platform) ViewEntryMaterial(ctx context.Context, q *api.EntryMaterialViewRequest) (*api.EntryMaterialBody, error) {
	// 日名册原件不借核验授权。
	if q.GetDaily() != nil {
		return s.dailyMaterial(ctx, q)
	}
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryMaterialBody, error) {
		// 页面只提交原单、原件和版本，导航定位由服务端重建。
		m, err := parseMaterialTarget(q.GetCaseId(), q.GetAssetId(), q.GetEdition())
		if err != nil {
			return nil, err
		}
		a, err := entryOriginals(w)
		if err != nil {
			return nil, err
		}
		route, err := a.Route(ctx, m.Case, m.Asset, m.Edition)
		if err != nil {
			return nil, err
		}
		// 核验查看复用受控三段记录与完整返回登记。
		outer, err := receive((ViewService{Store: a.Repo()}).Receive(ctx, m.request(route)))
		return outer, err
	})
}

// AckEntryMaterialView 客户端回传查阅键确认已完整展示。
func (s *Platform) AckEntryMaterialView(ctx context.Context, q *api.EntryMaterialViewAck) (*api.Empty, error) {
	// 日名册原件不借核验授权。
	if q.GetDaily() != nil {
		return s.dailyShown(ctx, q)
	}
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.Empty, error) {
		// 回执编号和查阅键必须同时为本次核验输入。
		m, err := parseMaterialTarget(q.GetCaseId(), q.GetAssetId(), q.GetEdition())
		if err != nil || !viewKey(q.GetReadKey()) {
			return nil, roles.ErrInvalid
		}
		a, err := entryOriginals(w)
		if err != nil {
			return nil, err
		}
		route, err := a.Route(ctx, m.Case, m.Asset, m.Edition)
		if err != nil {
			return nil, err
		}
		// 同一查阅键只登记一次展示，跨件和旧键由仓储拒绝。
		return confirmEntryShown(ctx, a, per.ViewTicket{Request: m.request(route), ReadKey: q.GetReadKey()})
	})
}

// confirmEntryShown 查看记录必须与本次核验来源一致。
func confirmEntryShown(ctx context.Context, a directory.EntryOriginalAccess, t per.ViewTicket) (*api.Empty, error) {
	if err := (ViewService{Store: a.Repo()}).Displayed(ctx, t); err != nil {
		return nil, err
	}
	return &api.Empty{}, nil
}

// materialTarget 页面只能指定原单、原件和版本，其余定位均由服务端重建。
type materialTarget struct {
	Case    int64 // 原单
	Asset   int64 // 单人原件
	Edition int64 // 原件版
}

// parseMaterialTarget 三个编号都必须是规范十进制正编号。
func parseMaterialTarget(caseID, asset, edition string) (materialTarget, error) {
	out := materialTarget{}
	for _, v := range []struct {
		raw string // 页面原文
		dst *int64 // 解析结果
	}{{caseID, &out.Case}, {asset, &out.Asset}, {edition, &out.Edition}} {
		n, err := directory.ParseRecordID(v.raw)
		if err != nil || n <= 0 {
			return materialTarget{}, roles.ErrInvalid
		}
		*v.dst = n
	}
	return out, nil
}

// request 组合本次定位，原件和版本必须与页面一致。
func (m materialTarget) request(route per.ViewRoute) per.ViewRequest {
	return per.ViewRequest{Route: route, Asset: m.Asset, Edition: m.Edition}
}

// receive 把内部交接正文转成返回体，媒体类型只取自已验真的扩展名。
func receive(r ViewReceipt, err error) (*api.EntryMaterialBody, error) {
	if err != nil {
		return nil, err
	}
	media := materialMedia(r.Extension)
	if media == "" || len(r.Content) == 0 {
		clear(r.Content)
		return nil, errView
	}
	return &api.EntryMaterialBody{Content: r.Content, MediaType: media, Extension: r.Extension, ReadKey: r.Key}, nil
}

// viewKey 查阅键是服务器签发的随机串，不接受空白或超长输入。
func viewKey(key string) bool {
	return len(key) >= 16 && len(key) <= 128
}

// viewReason 异议和登录说明均须为有效文本且不含控制字符。
func viewReason(reason string) bool {
	_, ok := per.ProfileText(reason, 500)
	return ok
}

// VerifyEntryItem 逐项通过或退回补交，凭据按本次实际查看记录或密封说明回查。
func (s *Platform) VerifyEntryItem(ctx context.Context, q *api.EntryItemVerifyRequest) (*api.EntryVerifyReceipt, error) {
	return s.verifyEntryItem(ctx, q)
}

// ResolveEntryDispute 异议核实无误时写明结果。
func (s *Platform) ResolveEntryDispute(ctx context.Context, q *api.EntryDisputeResolveRequest) (*api.EntryVerifyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerifyReceipt, error) {
		if _, err := directory.ParseVerifyTarget(q.GetTarget()); err != nil || !viewReason(q.GetReason()) {
			return nil, roles.ErrInvalid
		}
		return s.runEntryDispute(ctx, w, q)
	})
}

// WitnessEntryProxy 本人登录不了时由获权 HR 逐项当面核对。
func (s *Platform) WitnessEntryProxy(ctx context.Context, q *api.EntryWitnessRequest) (*api.EntryVerifyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerifyReceipt, error) {
		if _, err := directory.ParseVerifyTarget(q.GetTarget()); err != nil || len(q.GetItems()) == 0 || !viewReason(q.GetLoginReason()) {
			return nil, roles.ErrInvalid
		}
		return s.runEntryWitness(ctx, w, q)
	})
}

// ReadEntryVerification 经办回读当前核验状态，只按原单定位。
func (s *Platform) ReadEntryVerification(ctx context.Context, q *api.EntryVerifyReadRequest) (*api.EntryVerificationView, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerificationView, error) {
		// 只按原单读，页面版本和代次由锁内原单重新给出。
		caseID, err := directory.ParseRecordID(q.GetCaseId())
		if err != nil || caseID <= 0 {
			return nil, roles.ErrInvalid
		}
		// 审批和到岗各用自己的查阅资格，不能取得经办视图。
		if q.GetReveal() != "" || q.GetPurpose() == "EDIT_JOB" || q.GetPurpose() == "DETAIL" {
			return entryRowDetail(ctx, w, caseID, q)
		}
		if q.GetPurpose() == "ARRIVAL" {
			return arrivalPage(ctx, w, caseID)
		}
		if q.GetPurpose() == "APPROVAL" {
			return approvalPage(ctx, w, caseID)
		}
		return s.handlerReview(ctx, w, caseID, q.GetPurpose())
	})
}

// handlerReview 经办及当面核对按当前步骤逐项授权。
func (s *Platform) handlerReview(ctx context.Context, w directory.Workflow, caseID int64, purpose string) (*api.EntryVerificationView, error) {
	// 其他页面从当前原单读取，每类用途在锁内单独核权。
	var out *api.EntryVerificationView
	err := w.VerifyEntryRead(ctx, caseID, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		page, err := work.ReviewPage(ctx, purpose, s.reviewStore(work, purpose))
		if err != nil {
			return err
		}
		// 核验与代录的额外信息分别按当前用途投影。
		out, err = entryReviewView(page)
		if err == nil && purpose == "VERIFY" {
			return s.reviewControls(w, work, page, out)
		}
		if err == nil && purpose == "PROXY" {
			// 已授权的代录页只采用本单签署事件，不用当前稿的更新时间推算。
			out.SubmittedAt = page.Page.ProxyAt
			port := entryVerifyPort{work: work, store: s.reviewStore(work, purpose)}
			err = port.proxyPage(ctx, tx, out)
		}
		return err
	})
	return out, err
}

// ViewApprovalOriginal 审批人查看本修订必看原件，任务和池行由服务端确定。
func (s *Platform) ViewApprovalOriginal(ctx context.Context, q *api.ApprovalOriginalViewRequest) (*api.EntryMaterialBody, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryMaterialBody, error) {
		// 页面只提交原单、原件和版本，任务与池行由服务端补齐。
		m, err := parseMaterialTarget(q.GetCaseId(), q.GetAssetId(), q.GetEdition())
		if err != nil {
			return nil, err
		}
		a, err := approvalOriginals(w)
		if err != nil {
			return nil, err
		}
		// 审批原件沿用同一套当前任务定位和三段记录。
		route, err := a.ApprovalRoute(ctx, m.Case, m.Asset, m.Edition)
		if err != nil {
			return nil, err
		}
		return receive((ViewService{Store: a.Repo()}).Receive(ctx, m.request(route)))
	})
}

// AckApprovalOriginal 审批人回传查阅键确认已完整展示，仍以本次核看记录为准。
func (s *Platform) AckApprovalOriginal(ctx context.Context, q *api.ApprovalOriginalViewAck) (*api.Empty, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.Empty, error) {
		// 回执必须带同一次审批原件的编号与查阅键。
		m, err := parseMaterialTarget(q.GetCaseId(), q.GetAssetId(), q.GetEdition())
		if err != nil || !viewKey(q.GetReadKey()) {
			return nil, roles.ErrInvalid
		}
		a, err := approvalOriginals(w)
		if err != nil {
			return nil, err
		}
		route, err := a.ApprovalRoute(ctx, m.Case, m.Asset, m.Edition)
		if err != nil {
			return nil, err
		}
		// 同一查阅键只回执一次，批准仍只认完整展示记录。
		if err = (ViewService{Store: a.Repo()}).Displayed(ctx, per.ViewTicket{Request: m.request(route), ReadKey: q.GetReadKey()}); err != nil {
			return nil, err
		}
		return &api.Empty{}, nil
	})
}
