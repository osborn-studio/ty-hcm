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
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryMaterialBody, error) {
		if !materialViewInput(q.GetCaseId(), q.GetAssetId(), q.GetEdition()) {
			return nil, roles.ErrInvalid
		}
		return nil, errVerifyDependency
	})
}

// materialViewInput 原件查看的三个编号都必须是规范十进制字符串。
func materialViewInput(ids ...string) bool {
	for _, raw := range ids {
		if n, err := directory.ParseRecordID(raw); err != nil || n <= 0 {
			return false
		}
	}
	return true
}

// AckEntryMaterialView 客户端回传查阅键确认已完整展示。
func (s *Platform) AckEntryMaterialView(ctx context.Context, q *api.EntryMaterialViewAck) (*api.Empty, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.Empty, error) {
		if !materialViewInput(q.GetCaseId(), q.GetAssetId(), q.GetEdition()) || !viewKey(q.GetReadKey()) {
			return nil, roles.ErrInvalid
		}
		return nil, errVerifyDependency
	})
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

// VerifyEntryItem 逐项通过或退回补交。
func (s *Platform) VerifyEntryItem(ctx context.Context, q *api.EntryItemVerifyRequest) (*api.EntryVerifyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerifyReceipt, error) {
		if _, err := directory.ParseVerifyTarget(q.GetTarget()); err != nil || q.GetItem() == "" || q.GetGeneration() <= 0 {
			return nil, roles.ErrInvalid
		}
		return nil, errVerifyDependency
	})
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
		// 回读只投影状态，不写命令、不生成审计事件。
		var out *api.EntryVerificationView
		err = w.VerifyEntryRead(ctx, caseID, func(ctx context.Context, _ *ent.Tx, work *directory.VerifyWork) error {
			state, err := work.ReadVerifyState(ctx)
			if err != nil {
				return err
			}
			out = verificationView(state)
			return nil
		})
		return out, err
	})
}

// ViewApprovalOriginal 审批人查看本修订必看原件。
func (s *Platform) ViewApprovalOriginal(ctx context.Context, q *api.ApprovalOriginalViewRequest) (*api.EntryMaterialBody, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryMaterialBody, error) {
		if !materialViewInput(q.GetCaseId(), q.GetAssetId(), q.GetEdition()) {
			return nil, roles.ErrInvalid
		}
		return nil, errVerifyDependency
	})
}

// AckApprovalOriginal 审批人回传查阅键确认已完整展示。
func (s *Platform) AckApprovalOriginal(ctx context.Context, q *api.ApprovalOriginalViewAck) (*api.Empty, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.Empty, error) {
		if !materialViewInput(q.GetCaseId(), q.GetAssetId(), q.GetEdition()) || !viewKey(q.GetReadKey()) {
			return nil, roles.ErrInvalid
		}
		return nil, errVerifyDependency
	})
}
