// 异议和当面核对复用同一核验端口，决定、原因和证据在同一事务提交。
package service

import (
	"context"
	"encoding/json"
	"fmt"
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
	command := disputeCommand(parsed, q)
	// 决定和经办权限均从锁内原单取得。
	err = w.VerifyEntry(ctx, command, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		if work.Prior {
			return nil
		}
		port := &entryVerifyPort{work: work, store: s.Materials(work.Doc.TenantID)}
		return port.resolveDispute(ctx, tx, q, command.Action)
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

// decisionScope 异议与当面核对只读状态，不需要解封整份代录或原代录原因。
func (p *entryVerifyPort) decisionScope(ctx context.Context) (ProxyScope, error) {
	p.store.Session = p.work.Account
	st, err := p.work.ReadVerifyState(ctx)
	if err != nil {
		return ProxyScope{}, err
	}
	authority := fmt.Sprintf("%d:%d", p.work.Fields.Company, p.work.Fields.Store)
	return ProxyScope{Actor: p.reviewActor(authority), Review: verificationFromState(st, authority)}, nil
}

// resolveDispute 调用既有异议判定后追加 UPHOLD 或 REOPEN。
func (p *entryVerifyPort) resolveDispute(ctx context.Context, tx *ent.Tx, q *api.EntryDisputeResolveRequest, kind string) error {
	scope, err := p.decisionScope(ctx)
	if err != nil {
		return err
	}
	review := scope.Review
	if err = review.Resolve(scope.Actor, q.GetReason(), q.GetWrong()); err != nil {
		return err
	}
	action := per.ProxyAction{Kind: kind, Checked: scope.Review.Answer.Disputed}
	return p.recordDecision(ctx, tx, review, proxyDecision{action, "entry/dispute", q.GetReason()})
}

// proxyDecision 经服务核准的动作和待密封的独立说明。
type proxyDecision struct {
	action per.ProxyAction // 本次办理项目
	scope  string          // 说明用途
	reason string          // 仅供密封
}

// recordDecision 命令、密封原因和证据在同一企业锁内写入。
func (p *entryVerifyPort) recordDecision(ctx context.Context, tx *ent.Tx, review EntryVerification, d proxyDecision) error {
	receipt := map[string]string{"stage": review.Stage, "mode": review.Mode, "confirmation": review.ConfirmationLabel()}
	version := p.work.Doc.Version
	cmd, err := p.work.RecordProxyAction(d.action.Kind, version, version+1, receipt)
	if err != nil {
		return err
	}
	p.command = cmd
	// 命令只保存摘要，说明按所在业务用途独立密封。
	raw := []byte(d.reason)
	defer clear(raw)
	d.action.ReasonRef, err = p.seal(ctx, tx, sealInput{item: "REASON", scope: d.scope, raw: raw})
	if err != nil {
		return err
	}
	return p.appendDecision(ctx, tx, d.action)
}

// appendDecision 共用资料核实只记核实人和密封说明，后续必须由本人确认当版现值。
func (p *entryVerifyPort) appendDecision(ctx context.Context, tx *ent.Tx, action per.ProxyAction) error {
	if p.work.Doc.FillMode == "SELF" && !perstore.EntryConfirmationAllowed(ctx, tx, p.work.Doc) {
		if action.Kind != "UPHOLD" || p.work.Doc.Stage != "SUPPLEMENT" {
			return roles.ErrConflict
		}
		resolution := data.SharedResolution{Command: p.command.ID, ReasonRef: action.ReasonRef, Actor: p.work.Actor}
		return data.ResolveSharedDispute(ctx, tx, p.work.Doc, resolution)
	}
	event := perstore.ProxyEvent{Command: p.command, Actor: p.work.Actor, Action: action}
	return event.Append(ctx, tx, p.work.Doc)
}

// runEntryWitness 有权 HR 当面声明无法登录并逐项核对本版全部资料。
func (s *Platform) runEntryWitness(ctx context.Context, w directory.Workflow, q *api.EntryWitnessRequest) (*api.EntryVerifyReceipt, error) {
	parsed, err := directory.ParseVerifyTarget(q.GetTarget())
	if err != nil {
		return nil, err
	}
	access, err := entryOriginals(w)
	if err != nil {
		return nil, err
	}
	command := directory.VerifyCommand{Target: parsed, Kind: "inPerson", Action: "WITNESS", Request: q.GetRequestId(), Summary: mustJSON(q)}
	err = w.VerifyEntry(ctx, command, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		if work.Prior {
			return nil
		}
		// 回查采用实际登录的原件访问身份。
		port := &entryVerifyPort{work: work, store: access.Store, access: access}
		return port.witness(ctx, tx, q)
	})
	if err != nil {
		return nil, err
	}
	return readEntryReceipt(ctx, w, parsed.Case)
}

// witness 先验全项真实凭据，再保存登录声明和当面结果。
func (p *entryVerifyPort) witness(ctx context.Context, tx *ent.Tx, q *api.EntryWitnessRequest) error {
	right, ok := p.work.WitnessRight()
	if !ok {
		return roles.ErrForbidden
	}
	scope, err := p.decisionScope(ctx)
	if err != nil {
		return err
	}
	// 权限通过后才回查原件。
	proofs, err := p.witnessProofs(ctx, tx, scope, q.GetItems())
	if err != nil {
		return err
	}
	meeting := p.meeting(scope, q, proofs)
	if err = scope.Review.Meet(scope.Actor, meeting); err != nil {
		return err
	}
	// 仅持久化已经逐项核准的清单，顺序固定便于回查。
	checked := scope.Review.Items()
	slices.Sort(checked)
	action := per.ProxyAction{Kind: "WITNESS", Right: right, Checked: checked}
	return p.recordDecision(ctx, tx, scope.Review, proxyDecision{action, "entry/login", meeting.LoginReason})
}

// witnessProofs 逐项核对本版代次与真实展示记录，证件、银行卡和手机分别取依据。
func (p *entryVerifyPort) witnessProofs(ctx context.Context, tx *ent.Tx, scope ProxyScope, items map[string]*api.EntryWitnessItem) (map[string]int64, error) {
	required := scope.Review.Items()
	if err := p.checkWitnessItems(scope.Review, items); err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(items))
	// 每个必核项都必须提交当前代次与匹配的凭据。
	for _, key := range required {
		item := items[key]
		if key == "phone" {
			continue
		}
		// 照片与派生字段都查对应版本的展示回执。
		proof, err := p.witnessProof(ctx, tx, scope.Review, itemInput{item: key, readKey: item.GetReadKey()})
		if err != nil {
			return nil, roles.ErrConflict
		}
		out[key] = proof
	}
	return out, nil
}

// witnessProof 与逐项核验共用当前登录、VERIFY 定位和同一事务内的整件及单项回查。
func (p *entryVerifyPort) witnessProof(ctx context.Context, tx *ent.Tx, v EntryVerification, in itemInput) (int64, error) {
	run := itemApply{ctx: ctx, tx: tx, work: p.work, access: p.access, in: in}
	proof, err := run.resolveProof(directory.VerifyState{Generations: v.Generations})
	return proof.id, err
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

// validateWitnessItem 电话不冒用照片查看凭据，其他项目必须提供本版查看键。
func validateWitnessItem(item *api.EntryWitnessItem, key string, generation int32) error {
	if item == nil || item.GetGeneration() <= 0 || item.GetGeneration() != generation {
		return roles.ErrConflict
	}
	if key == "phone" && item.GetReadKey() != "" || key != "phone" && !viewKey(item.GetReadKey()) {
		return roles.ErrInvalid
	}
	return nil
}

// disputeCommand 依实际决定选择经办或到岗核对权限。
func disputeCommand(parsed directory.VerifyTarget, q *api.EntryDisputeResolveRequest) directory.VerifyCommand {
	command := directory.VerifyCommand{Target: parsed, Kind: "proxyFill", Action: "UPHOLD", Request: q.GetRequestId(), Summary: mustJSON(q)}
	if q.GetWrong() {
		command.Kind, command.Action = "inPerson", "REOPEN"
	}
	return command
}

// checkWitnessItems 先核全项代次及现场异议，避免漏项时读取任何原件记录。
func (p *entryVerifyPort) checkWitnessItems(review EntryVerification, items map[string]*api.EntryWitnessItem) error {
	required := review.Items()
	if len(items) != len(required) {
		return roles.ErrInvalid
	}
	for _, key := range required {
		if err := validateWitnessItem(items[key], key, review.generation(key)); err != nil {
			return err
		}
	}
	return p.work.WitnessIssue()
}
