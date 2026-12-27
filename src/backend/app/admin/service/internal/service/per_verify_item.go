// 逐项核验按本单当前经办和核验职责处理，照片凭据取自本次 VERIFY 展示记录。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryReviewFields 逐项退回后本人或代录可处理的受控字段，不包含只读安排。
func entryReviewFields() []string {
	return []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo", "registration", "materials"}
}

// verifyEntryItem 先核页面版本与原始输入，再在统一锁内重验身份和凭据。
func (s *Platform) verifyEntryItem(ctx context.Context, q *api.EntryItemVerifyRequest) (*api.EntryVerifyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerifyReceipt, error) {
		target, err := directory.ParseVerifyTarget(q.GetTarget())
		if err != nil || target.Case <= 0 {
			return nil, roles.ErrInvalid
		}
		item := q.GetItem()
		note, ok := "", true
		if q.GetExplanation() != "" {
			note, ok = per.ProfileText(q.GetExplanation(), 500)
		}
		if !ok || item == "" || q.GetGeneration() <= 0 || q.GetRequestId() == "" {
			return nil, roles.ErrInvalid
		}
		if q.GetReadKey() != "" && !viewKey(q.GetReadKey()) {
			return nil, roles.ErrInvalid
		}
		a, err := entryOriginals(w)
		if err != nil {
			return nil, err
		}
		cmd := directory.VerifyCommand{Target: target, Kind: "verify", Request: q.GetRequestId(), Summary: verifyItemSummary(q, item, note)}
		var out *api.EntryVerifyReceipt
		err = w.VerifyEntry(ctx, cmd, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
			receipt, err := s.applyEntryItem(ctx, tx, work, a, q, item, note)
			if err == nil {
				out = receipt
			}
			return err
		})
		return out, err
	})
}

// verifyItemSummary 同请求号下业务字段必须完全一致，重试才能回读原受理。
func verifyItemSummary(q *api.EntryItemVerifyRequest, item, note string) string {
	raw, _ := json.Marshal([]any{q.GetTarget().GetCaseId(), q.GetTarget().GetRevisionId(), q.GetTarget().GetVersion(),
		q.GetTarget().GetFillEpoch(), item, q.GetGeneration(), q.GetPass(), q.GetVerified(), q.GetReadKey(), note,
		q.GetOtherOwner(), q.GetOwnerConfirmed()})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// applyEntryItem 只允许本单当前经办核验，并复用同一套逐项判断及写入。
func (s *Platform) applyEntryItem(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork, a directory.EntryOriginalAccess,
	q *api.EntryItemVerifyRequest, item, note string) (*api.EntryVerifyReceipt, error) {
	if work == nil || work.Doc == nil || work.Doc.Kind != "ENTRY" || !currentEntryHandler(work) {
		return nil, roles.ErrForbidden
	}
	rights, err := work.Rights(item)
	if err != nil || !rights.Handle || !rights.Field {
		return nil, roles.ErrForbidden
	}
	state, err := work.ReadVerifyState(ctx)
	if err != nil {
		return nil, err
	}
	if work.Prior {
		return entryVerifyReceipt(state), nil
	}
	if item == "phone" && (note == "" || q.GetReadKey() != "") {
		return nil, roles.ErrInvalid
	}
	if item != "phone" && q.GetReadKey() == "" {
		return nil, roles.ErrInvalid
	}
	actor := itemReviewActor(rights)
	rule := entryRuleFromState(state, actor)
	check := ItemCheck{Field: item, Generation: int32(q.GetGeneration()), SeenBy: actor.Stamp(), Proof: 1, At: work.Now,
		Recognition: "MANUAL", Verified: q.GetVerified(), Pass: q.GetPass(), Explanation: note,
		OtherOwner: q.GetOtherOwner(), OwnerConfirmed: q.GetOwnerConfirmed()}
	if err = rule.Check(actor, check); err != nil {
		return nil, err
	}
	// 命令必须先于说明密封和结论写入，整个回调失败随事务回滚。
	before := work.Doc.Version
	cmd, err := work.StartCommand()
	if err != nil {
		return nil, err
	}
	decision, err := buildItemDecision(ctx, tx, work, a, state, q, item, note, cmd.ID)
	if err != nil {
		return nil, err
	}
	review := data.EntryReviewCommand{Tenant: work.Doc.TenantID, Book: work.Doc.BookID, Member: rights.Member, Binding: rights.Binding,
		Actor: rights.Actor, OwnerEpoch: work.Doc.OwnerEpoch,
		Target:  data.FormTarget{Case: work.Doc.CaseID, Revision: work.Doc.RevisionID, Version: work.Doc.Version, Epoch: work.Doc.FillEpoch},
		Command: cmd.ID, At: work.Now, Digest: work.Request.Digest, Action: "CHECK", Permitted: entryReviewFields(),
		Items: []data.EntryItemDecision{decision}}
	if err = data.RecordEntryReview(ctx, tx, review); err != nil {
		return nil, err
	}
	fresh, err := tx.HcmPerDocket.Get(ctx, work.Doc.ID)
	if err != nil {
		return nil, roles.ErrConflict
	}
	work.Doc = fresh
	next, err := work.ReadVerifyState(ctx)
	if err != nil {
		return nil, err
	}
	if err = work.Audit(cmd, before, fresh.Version, map[string]string{"item": item, "pass": strconv.FormatBool(q.GetPass())}); err != nil {
		return nil, err
	}
	return entryVerifyReceipt(next), nil
}

// currentEntryHandler 核验阶段只限当前经办，不能由同店其他核验人代核。
func currentEntryHandler(work *directory.VerifyWork) bool {
	return work.Doc.OwnerMember > 0 && work.Doc.OwnerBindingID > 0 &&
		int64(work.Actor.MemberID) == work.Doc.OwnerMember && work.Actor.BindingID == work.Doc.OwnerBindingID
}

// itemReviewActor 本次核验的实际身份和独立权限，由锁内矩阵重建。
func itemReviewActor(r directory.VerifyRights) ReviewActor {
	return ReviewActor{Member: r.Member, Binding: r.Binding, Epoch: r.Epoch, Actor: r.Actor, Authority: r.Authority,
		Handle: r.Handle, Original: r.Original, Card: r.Card, Meet: r.Meet}
}

// entryRuleFromState 复用既有逐项判定字段，只补当前授权摘要和已落库结论。
func entryRuleFromState(state directory.VerifyState, actor ReviewActor) EntryVerification {
	v := EntryVerification{LoginUnavailable: state.LoginUnavailable, Stage: state.Stage, Mode: state.Mode, Start: state.Start,
		Version: state.Version, Owner: actor.Stamp(), Registration: state.Registration, Materials: state.Materials,
		DuplicateClear: state.DuplicateClear, Generations: state.Generations, Results: map[string]ItemResult{}}
	// 当前记录有日期来源时按实际截止日判断；无来源时保持不误判已过期。
	v.ValidThrough = state.Start
	for _, r := range state.Results {
		if r.Generation != state.Generations[r.Item] {
			continue
		}
		v.Results[r.Item] = ItemResult{ItemCheck: ItemCheck{Field: r.Item, Generation: r.Generation, Proof: r.Proof, At: r.At,
			Pass: r.Pass, Verified: r.Pass, SeenBy: reviewStamp(r, actor)}, Manual: true}
	}
	return v
}

// reviewStamp 已落库结论沿用原核看人，授权摘要按当前同一核验动作补齐。
func reviewStamp(r directory.VerifyConclusion, actor ReviewActor) ReviewStamp {
	return ReviewStamp{Member: r.Member, Binding: r.Binding, Epoch: actor.Epoch, Actor: r.Actor, Principal: r.Principal, Authority: actor.Authority}
}

// entryVerifyReceipt 写入后只回读页面版本、步骤、方式和本人确认状态。
func entryVerifyReceipt(state directory.VerifyState) *api.EntryVerifyReceipt {
	return &api.EntryVerifyReceipt{Target: verifyTargetView(state), Stage: state.Stage, Mode: state.Mode, Confirmation: confirmationLabel(state)}
}

// buildItemDecision 按项目来源生成凭据引用：手机密封说明，其余回查本次展示记录。
func buildItemDecision(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork, a directory.EntryOriginalAccess,
	state directory.VerifyState, q *api.EntryItemVerifyRequest, item, note string, command int64) (data.EntryItemDecision, error) {
	d := data.EntryItemDecision{Key: item, Generation: int32(q.GetGeneration()), Pass: q.GetPass()}
	if item == "phone" {
		if q.GetReadKey() != "" {
			return d, roles.ErrInvalid
		}
		ref, err := data.SealEntryReviewNote(ctx, tx, a.Store, work.Doc, command, item, note)
		if err != nil {
			return d, roles.ErrConflict
		}
		d.Proof, d.Reason, d.ProofKind = ref, ref, "PHONE"
		return d, nil
	}
	// 非手机项均按本次实际查看记录回查，失败不产生任何结论。
	if note != "" {
		ref, err := data.SealEntryReviewNote(ctx, tx, a.Store, work.Doc, command, item, note)
		if err != nil {
			return d, roles.ErrConflict
		}
		d.Reason = ref
	}
	proof, err := resolveItemProof(ctx, tx, work, a, state, q.GetReadKey(), item)
	if err != nil {
		return d, err
	}
	d.Proof, d.ProofKind, d.Asset, d.Edition, d.SourceKey, d.Basis = proof.id, "VIEW", proof.asset, proof.edition, proof.source, proof.basis
	return d, nil
}

// itemProof 本次展示记录及对应原件版本。
type itemProof struct {
	id      int64  // HcmPerViewLog 展示记录
	asset   int64  // 原件
	edition int64  // 原件版本
	source  string // 正式闸门识别的照片来源
	basis   string // 照片当前依据摘要
}

// resolveItemProof 照片及照片派生项按当前字段版本取原件，再回查本次展示记录。
func resolveItemProof(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork, a directory.EntryOriginalAccess, state directory.VerifyState, key, item string) (itemProof, error) {
	route := itemViewRoute(work, a)
	if field, ok := directory.VerifyPhotoField(item); ok {
		day := work.Doc.EffectiveOn.Format(time.DateOnly)
		j, err := data.CurrentPhoto(work.Doc, field, day, "MANUAL")
		if err != nil {
			return itemProof{}, roles.ErrConflict
		}
		if int32(j.Generation) != state.Generations[item] {
			return itemProof{}, roles.ErrConflict
		}
		id, err := a.Proof(ctx, tx, per.ViewRequest{Route: route, Asset: j.Asset, Edition: j.Edition}, key)
		if err != nil {
			return itemProof{id: id}, err
		}
		return itemProof{id: id, asset: j.Asset, edition: j.Edition, source: fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition), basis: j.Basis}, nil
	}
	files, err := photoItemFiles(work.Doc, item)
	if err != nil {
		return itemProof{}, err
	}
	for _, file := range files {
		id, err := a.Proof(ctx, tx, per.ViewRequest{Route: route, Asset: file.ID, Edition: file.Edition}, key)
		if err == nil {
			basis := photoItemBasis(work.Doc, item)
			return itemProof{id: id, asset: file.ID, edition: file.Edition, source: fmt.Sprintf("ASSET/%d/%d", file.ID, file.Edition), basis: basis}, nil
		}
	}
	return itemProof{}, roles.ErrConflict
}

// itemViewRoute 重建当前经办的 VERIFY 查看定位，不携带领取页面的任务或池行。
func itemViewRoute(work *directory.VerifyWork, a directory.EntryOriginalAccess) per.ViewRoute {
	actor, d := a.Workflow.Editor.Actor, work.Doc
	return per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(actor.UserID), Binding: work.Actor.BindingID,
		Case: d.CaseID, Revision: d.RevisionID, OwnerEpoch: d.OwnerEpoch, Purpose: "VERIFY"}
}

// photoItemFiles 整张证件或卡照的当前原件，只取当前办理稿实际引用的文件。
func photoItemFiles(doc *ent.HcmPerDocket, item string) ([]per.Original, error) {
	var content struct {
		Originals per.OriginalSet `json:"originals"` // 身份证多个面
		Card      per.Original    `json:"card"`      // 整张卡照
	}
	if json.Unmarshal(doc.Form, &content) != nil {
		return nil, roles.ErrConflict
	}
	if item == "identity.photo" {
		if len(content.Originals.Files) == 0 {
			return nil, roles.ErrConflict
		}
		return content.Originals.Files, nil
	}
	if item == "bank.photo" && content.Card.ID > 0 {
		return []per.Original{content.Card}, nil
	}
	return nil, roles.ErrConflict
}

// photoItemBasis 整件照片沿用其对照字段的当前依据，便于正式闸门核对。
func photoItemBasis(doc *ent.HcmPerDocket, item string) string {
	field := per.CardNumber
	if item == "identity.photo" {
		field = per.IDName
	}
	j, err := data.CurrentPhoto(doc, field, doc.EffectiveOn.Format(time.DateOnly), "MANUAL")
	if err != nil {
		return ""
	}
	return j.Basis
}

// itemError 原规则错误按本模块稳定类别返回。
func itemError(err error) error {
	switch {
	case errors.Is(err, roles.ErrForbidden):
		return roles.ErrForbidden
	case errors.Is(err, roles.ErrConflict):
		return roles.ErrConflict
	case errors.Is(err, roles.ErrInvalid):
		return roles.ErrInvalid
	}
	return err
}
