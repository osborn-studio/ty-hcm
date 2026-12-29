// 同批退回共用单据版本、命令和事务，任一项核验失败均不推进补交。
package service

import (
	"context"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"strings"
)

// returnInputs 每个项目独立复用单项说明及凭证校验，不接受混用通过动作。
func returnInputs(q *api.EntryItemVerifyRequest) ([]itemInput, error) {
	if q.Item != "" || q.Generation != 0 || q.Pass || q.Verified || q.ReadKey != "" || q.Explanation != "" || q.OtherOwner || q.OwnerConfirmed || q.Expired != nil {
		return nil, roles.ErrInvalid
	}
	var inputs []itemInput
	seen := map[string]bool{}
	for _, row := range q.Returns {
		if seen[row.GetItem()] || row.GetExplanation() == "" {
			return nil, roles.ErrInvalid
		}
		seen[row.GetItem()] = true
		// 同批只认外层请求号和页面版本。
		in, err := parseItemInput(&api.EntryItemVerifyRequest{Target: q.Target, RequestId: q.RequestId, Item: row.Item, Generation: row.Generation, ReadKey: row.ReadKey, Explanation: row.Explanation, OtherOwner: row.OtherOwner})
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, in)
	}
	return inputs, nil
}

// returnItems 以所有退回原因和展示键共同标识一次受理。
func (s *Platform) returnItems(ctx context.Context, w directory.Workflow, q *api.EntryItemVerifyRequest) (*api.EntryVerifyReceipt, error) {
	inputs, err := returnInputs(q)
	if err != nil {
		return nil, err
	}
	a, err := entryOriginals(w)
	if err != nil {
		return nil, err
	}
	cmd, err := returnCommand(q, a, inputs[0].target)
	if err != nil {
		return nil, err
	}
	// 同一原单只受理一次。
	var out *api.EntryVerifyReceipt
	err = w.VerifyEntry(ctx, cmd, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		run := itemApply{ctx: ctx, tx: tx, work: work, access: a}
		out, err = run.returnBatch(inputs)
		return err
	})
	return out, err
}

// returnBatch 同单重试仍校验当前经办人和每一项权限。
func (run itemApply) returnBatch(inputs []itemInput) (*api.EntryVerifyReceipt, error) {
	if !run.currentHandler() {
		return nil, roles.ErrForbidden
	}
	state, err := run.work.ReadVerifyState(run.ctx)
	if err != nil {
		return nil, err
	}
	checks, err := run.checkedReturns(state, inputs)
	if err != nil {
		return nil, err
	}
	// 重放不会再次发送补交或写入核验证据。
	if run.work.Prior {
		return entryVerifyReceipt(state), nil
	}
	return checks[0].storeReturns(state, checks)
}

// storeReturns 逐项保留证据，整批只变更一次原单版本和办理步骤。
func (run itemApply) storeReturns(state directory.VerifyState, checks []itemApply) (*api.EntryVerifyReceipt, error) {
	before := run.work.Doc.Version
	cmd, err := run.work.StartCommand()
	if err != nil {
		return nil, err
	}
	// 命令统一记录当前经办，逐项授权在密封前已核。
	rights, err := run.rights()
	if err != nil {
		return nil, err
	}
	review := run.review(rights, data.EntryItemDecision{}, cmd.ID)
	review.Items = nil
	keys, err := sealReturns(state, checks, &review)
	if err != nil {
		return nil, err
	}
	// 整批说明、结论和事件同事务提交。
	if err = data.RecordEntryReview(run.ctx, run.tx, review); err != nil {
		return nil, err
	}
	return run.finish(cmd, before, data.EntryItemDecision{Key: strings.Join(keys, ",")})
}

// returnCommand 同一请求号须核对整批说明及凭证。
func returnCommand(q *api.EntryItemVerifyRequest, a directory.EntryOriginalAccess, target directory.VerifyTarget) (directory.VerifyCommand, error) {
	raw, err := json.Marshal(q)
	if err != nil {
		return directory.VerifyCommand{}, roles.ErrInvalid
	}
	defer clear(raw)
	digest, err := a.Store.Keys.EntryDecisionDigest(raw)
	if err != nil {
		return directory.VerifyCommand{}, roles.ErrConflict
	}
	return directory.VerifyCommand{Target: target, Kind: "verify", Request: q.RequestId, Summary: digest}, nil
}

// checkedReturns 先核全批权限和凭据，完成后再进入密封步骤。
func (run itemApply) checkedReturns(state directory.VerifyState, inputs []itemInput) ([]itemApply, error) {
	checks := make([]itemApply, 0, len(inputs))
	for _, in := range inputs {
		run.in, run.photoState = in, ""
		rights, err := run.rights()
		if err != nil {
			return nil, err
		}
		// 已受理的核验不重新消费原件展示键。
		if !run.work.Prior {
			if err = run.check(itemReviewActor(rights), state); err != nil {
				return nil, err
			}
		}
		checks = append(checks, run)
	}
	return checks, nil
}

// sealReturns 每项密封和展示凭据按其原始业务键关联。
func sealReturns(state directory.VerifyState, checks []itemApply, review *data.EntryReviewCommand) ([]string, error) {
	var keys []string
	// 展示凭据和密封说明仍分别绑定实际项目。
	for _, check := range checks {
		d, err := check.decision(state, review.Command)
		if err != nil {
			return nil, err
		}
		review.Items = append(review.Items, d)
		keys = append(keys, d.Key)
	}
	return keys, nil
}

// markReturnable 仅核验用途调用，逐项复核当前经办的原件与字段权限。
func markReturnable(x *directory.VerifyWork, state directory.VerifyState, out *api.EntryVerificationView) {
	if state.Mode != "SELF" {
		return
	}
	for _, item := range out.Items {
		run := itemApply{work: x, in: itemInput{item: item.Item, generation: item.Generation}}
		rights, err := run.rights()
		if err != nil {
			continue
		}
		// 不可退的项目省略标记，避免客户端按字段存在性误开入口。
		if _, err = run.itemRule(state, itemReviewActor(rights)); err == nil {
			item.CanReturn = proto.Bool(true)
		}
	}
}

// itemRule 读取与提交共用本人退补条件，代录的经办自改和核验通过仍走原规则。
func (run itemApply) itemRule(state directory.VerifyState, actor ReviewActor) (EntryVerification, error) {
	rule := entryRuleFromState(state, actor)
	if run.in.pass || state.Mode == "PROXY" {
		return rule, nil
	}
	p := run.itemCheck(actor)
	if !run.currentHandler() || !rule.mayCheck(actor, p) || !state.ReturnFields[p.Field] {
		return rule, roles.ErrForbidden
	}
	// 只能退待核项或本代沿用项，不能覆盖本稿已有决定。
	if p.Generation != rule.generation(p.Field) {
		return rule, roles.ErrConflict
	}
	if _, exists := rule.Results[p.Field]; exists && !conclusionOf(state, p.Field).Carried {
		return rule, roles.ErrConflict
	}
	delete(rule.Results, p.Field)
	return rule, nil
}
