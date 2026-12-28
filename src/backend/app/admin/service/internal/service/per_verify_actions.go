// 异议和当面核对复用同一核验端口，决定、原因和证据在同一事务提交。
package service

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// runEntryDispute 核实无误或确认有误均保留原因，本人随后重新认可或走重开。
func (s *Platform) runEntryDispute(ctx context.Context, w directory.Workflow, q *api.EntryDisputeResolveRequest) (*api.EntryVerifyReceipt, error) {
	parsed, err := directory.ParseVerifyTarget(q.GetTarget())
	if err != nil {
		return nil, err
	}
	if s.Materials == nil {
		return nil, errVerifyDependency
	}
	kind := "proxyFill"
	if q.GetWrong() {
		kind = "inPerson"
	}
	summary := map[string]any{"target": parsed, "reason": q.GetReason(), "wrong": q.GetWrong()}
	action := "UPHOLD"
	if q.GetWrong() {
		action = "REOPEN"
	}
	command := directory.VerifyCommand{Target: parsed, Kind: kind, Action: action, Request: q.GetRequestId(), Summary: proxySummary(ProxyInput{Values: map[string]string{"summary": mustJSON(summary)}})}
	err = w.VerifyEntry(ctx, command, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		if work.Prior {
			return nil
		}
		port := &entryVerifyPort{work: work, store: s.Materials(work.Doc.TenantID)}
		return port.resolveDispute(ctx, tx, q.GetReason(), q.GetWrong())
	})
	if err != nil {
		return nil, err
	}
	return readEntryReceipt(ctx, w, parsed.Case)
}

// mustJSON 异议摘要只进入内存命令，不写日志。
func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// resolveDispute 调用既有异议判定后追加 UPHOLD 或 REOPEN。
func (p *entryVerifyPort) resolveDispute(ctx context.Context, tx *ent.Tx, reason string, wrong bool) error {
	scope, err := p.LockProxy(ctx, tx, formTarget(p.work.Doc))
	if err != nil {
		return err
	}
	review := scope.Review
	if err = review.Resolve(scope.Actor, reason, wrong); err != nil {
		return err
	}
	receipt := map[string]string{"stage": review.Stage, "mode": review.Mode, "confirmation": review.ConfirmationLabel()}
	kind := "UPHOLD"
	if wrong {
		kind = "REOPEN"
	}
	cmd, err := p.work.RecordProxyAction(kind, p.work.Doc.Version, p.work.Doc.Version+1, receipt)
	if err != nil {
		return err
	}
	p.command = cmd
	ref, err := p.seal(ctx, tx, sealInput{item: "REASON", scope: "entry/dispute", raw: []byte(reason)})
	if err != nil {
		return err
	}
	event := perstore.ProxyEvent{Command: cmd, Actor: p.work.Actor, Reason: scope.Facts.Proxy.Kind,
		Action: per.ProxyAction{Kind: kind, ReasonRef: ref, Checked: scope.Review.Answer.Disputed}}
	return event.Append(ctx, tx, p.work.Doc)
}

// runEntryWitness 有权 HR 当面声明无法登录并逐项核对本版全部资料。
func (s *Platform) runEntryWitness(ctx context.Context, w directory.Workflow, q *api.EntryWitnessRequest) (*api.EntryVerifyReceipt, error) {
	parsed, err := directory.ParseVerifyTarget(q.GetTarget())
	if err != nil {
		return nil, err
	}
	if s.Materials == nil {
		return nil, errVerifyDependency
	}
	command := directory.VerifyCommand{Target: parsed, Kind: "inPerson", Action: "WITNESS", Request: q.GetRequestId(), Summary: proxySummary(ProxyInput{Values: map[string]string{"witness": mustJSON(q)}})}
	err = w.VerifyEntry(ctx, command, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		if work.Prior {
			return nil
		}
		port := &entryVerifyPort{work: work, store: s.Materials(work.Doc.TenantID)}
		return port.witness(ctx, tx, q)
	})
	if err != nil {
		return nil, err
	}
	return readEntryReceipt(ctx, w, parsed.Case)
}

// witness 先验全项真实凭据，再保存登录声明和当面结果。
func (p *entryVerifyPort) witness(ctx context.Context, tx *ent.Tx, q *api.EntryWitnessRequest) error {
	scope, err := p.LockProxy(ctx, tx, formTarget(p.work.Doc))
	if err != nil {
		return err
	}
	proofs, err := p.witnessProofs(ctx, tx, scope, q.GetItems())
	if err != nil {
		return err
	}
	meeting := p.meeting(scope, q, proofs)
	if err = scope.Review.Meet(scope.Actor, meeting); err != nil {
		return err
	}
	receipt := map[string]string{"stage": scope.Review.Stage, "mode": scope.Review.Mode, "confirmation": scope.Review.ConfirmationLabel()}
	cmd, err := p.work.RecordProxyAction("WITNESS", p.work.Doc.Version, p.work.Doc.Version+1, receipt)
	if err != nil {
		return err
	}
	p.command = cmd
	ref, err := p.seal(ctx, tx, sealInput{item: "REASON", scope: "entry/login", raw: []byte(q.GetLoginReason())})
	if err != nil {
		return err
	}
	return p.appendWitness(ctx, tx, scope, q, ref)
}

// witnessProofs 逐项核对本版代次与真实展示记录，证件、银行卡和手机分别取依据。
func (p *entryVerifyPort) witnessProofs(ctx context.Context, tx *ent.Tx, scope ProxyScope, items map[string]*api.EntryWitnessItem) (map[string]int64, error) {
	required := scope.Review.Items()
	if len(items) != len(required) {
		return nil, roles.ErrInvalid
	}
	out := make(map[string]int64, len(items))
	// 每个必核项都必须提交当前代次与匹配的凭据。
	for _, key := range required {
		item := items[key]
		if item == nil || item.GetGeneration() <= 0 || int32(item.GetGeneration()) != witnessGeneration(scope.Review, key) {
			return nil, roles.ErrConflict
		}
		if key == "phone" {
			if item.GetReadKey() != "" {
				return nil, roles.ErrInvalid
			}
			continue
		}
		if !viewKey(item.GetReadKey()) {
			return nil, roles.ErrInvalid
		}
		proof, err := p.witnessProof(ctx, tx, key, item.GetReadKey())
		if err != nil {
			return nil, roles.ErrConflict
		}
		out[key] = proof
	}
	return out, nil
}

// witnessGeneration 以当前已核代次为准，页面自报旧代不能沿用。
func witnessGeneration(v EntryVerification, key string) int32 {
	if generation := v.Generations[key]; generation > 0 {
		return generation
	}
	return 1
}

// witnessProof 按当前资产和版本用共用回查口核对本次查看记录。
func (p *entryVerifyPort) witnessProof(ctx context.Context, tx *ent.Tx, item, key string) (int64, error) {
	assets, err := p.work.WitnessAssets(p.work.Doc, item)
	if err != nil || len(assets) == 0 {
		return 0, roles.ErrConflict
	}
	query := data.EntryViewProofQuery{Docket: p.work.Doc, User: int64(p.work.Account.UserID),
		Binding: p.work.Actor.BindingID, Key: key}
	// 整件照片可能有多面，命中当前引用的任一原件即可。
	for _, file := range assets {
		query.Asset, query.Edition = file.ID, file.Edition
		if id, err := data.ReadEntryViewProof(ctx, tx, query); err == nil && id > 0 {
			return id, nil
		}
	}
	return 0, roles.ErrConflict
}

// meeting 组装实际核对人、时间、版本和逐项证据。
func (p *entryVerifyPort) meeting(scope ProxyScope, q *api.EntryWitnessRequest, proofs map[string]int64) Meeting {
	items := make(map[string]int32, len(q.GetItems()))
	var proof int64
	for key, item := range q.GetItems() {
		items[key] = item.GetGeneration()
		proof = max(proof, proofs[key])
	}
	return Meeting{LoginReason: q.GetLoginReason(), Acknowledged: q.GetAcknowledged(), By: scope.Actor.Stamp(), Proof: proof,
		At: p.work.Now, Version: p.work.Doc.Version, Items: items}
}

// appendWitness 证据包含本版全部项目、完整授权和密封登录原因。
func (p *entryVerifyPort) appendWitness(ctx context.Context, tx *ent.Tx, scope ProxyScope, q *api.EntryWitnessRequest, reason int64) error {
	right, ok := p.work.WitnessRight()
	if !ok {
		return roles.ErrForbidden
	}
	checked := slices.Collect(maps.Keys(q.GetItems()))
	slices.Sort(checked)
	action := per.ProxyAction{Kind: "WITNESS", ReasonRef: reason, Right: right, Checked: checked}
	event := perstore.ProxyEvent{Command: p.command, Actor: p.work.Actor, Action: action, Reason: scope.Facts.Proxy.Kind}
	return event.Append(ctx, tx, p.work.Doc)
}
