// 全组共享一个核对摘要，各镜像分别保留可回查的证据和决定。
package perstore

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/flow"
)

// mirrorDecision 将同一份依据和摘要交给各账套独立留证。
type mirrorDecision struct {
	proof string // 规范化凭据摘要
	basis []byte // 不含人员原文的核对依据
}

// authorityProof 仅保留单份授权的动作、凭据和完整门店范围。
type authorityProof struct {
	Action string       `json:"action"` // 办理动作
	Basis  string       `json:"basis"`  // 受控依据引用
	Areas  []MirrorArea `json:"areas"`  // 授权范围
}

// mirrorProof 保存各账套一份修订与其全部来源行的对应关系。
type mirrorProof struct {
	Ref     MirrorRevision `json:"ref"`     // 真实修订
	Lines   []MirrorLine   `json:"lines"`   // 按明细标识排序的原件和门店
	Maker   authorityProof `json:"maker"`   // 办理资格
	Checker authorityProof `json:"checker"` // 核对资格
}

// orderedAreas 仅排序副本，授权与原件解出的范围都按账套、公司、门店稳定排列。
func orderedAreas(areas []MirrorArea) []MirrorArea {
	out := slices.Clone(areas)
	slices.SortFunc(out, func(a, b MirrorArea) int {
		return cmp.Or(cmp.Compare(a.Book, b.Book), cmp.Compare(a.Company, b.Company), cmp.Compare(a.Store, b.Store))
	})
	return out
}

// proof 隐去自然人和账户标识，只保留核准依据。
func (a MirrorAuthority) proof() authorityProof {
	return authorityProof{Action: a.Action, Basis: a.Basis, Areas: orderedAreas(a.Areas)}
}

// proof 逐行采用已经核对的原件，顺序由库内明细标识确定。
func (row mirrorLoaded) proof() mirrorProof {
	p := mirrorProof{Ref: row.input.Revision, Maker: row.input.Maker.proof(), Checker: row.input.Checker.proof()}
	// 排序副本避免重排调用方的原始范围。
	for _, source := range row.input.Lines {
		source.Areas = orderedAreas(source.Areas)
		p.Lines = append(p.Lines, source)
	}
	return p
}

// proof 保持原有按镜像列表计算摘要的口径，每份镜像增加逐行证据。
func (g *mirrorGroup) proof() (mirrorDecision, error) {
	rows := make([]mirrorProof, 0, len(g.rows))
	for _, row := range g.rows {
		rows = append(rows, row.proof())
	}
	// 退回凭证与批准凭证不能互换，既有批准依据维持原格式。
	raw, err := json.Marshal(rows)
	if err != nil {
		return mirrorDecision{}, err
	}
	if g.verdict.state == "RETURNED" {
		raw, err = json.Marshal(map[string]any{"decision": g.verdict.state, "rows": rows})
		if err != nil {
			return mirrorDecision{}, err
		}
	}
	basis, err := json.Marshal(map[string]any{"group": g.group(), "mirrors": json.RawMessage(raw)})
	return mirrorDecision{proof: digest(raw), basis: basis}, err
}

// commit 全部校验通过后才落各账套决定，任一失败由调用事务回滚。
func (g *mirrorGroup) commit(ctx context.Context, tx *ent.Tx) (string, error) {
	decision, err := g.proof()
	if err != nil {
		return "", err
	}
	// 所有镜像都使用锁内取得的同一时刻和同一摘要。
	for i := range g.rows {
		row := &g.rows[i]
		evidence, err := g.createProof(ctx, tx, row, decision)
		if err != nil {
			return "", err
		}
		if err := g.saveDecision(ctx, tx, row, evidence.ID); err != nil {
			return "", err
		}
	}
	return decision.proof, nil
}

// createProof 各账套保存自己的证据行，摘要与全组一致。
func (g *mirrorGroup) createProof(ctx context.Context, tx *ent.Tx, row *mirrorLoaded, decision mirrorDecision) (*ent.HcmPerEvidence, error) {
	c := row.input.Checker
	b := tx.HcmPerEvidence.Create().SetTenantID(row.input.Revision.Tenant).SetBookID(row.input.Revision.Book).
		SetMemberID(c.Member).SetBindingID(c.Binding).SetActorKey(c.Actor).SetCommandID(c.Command).SetRevisionID(row.input.Revision.Revision).
		SetEventKey("REVIEW").SetEdition(1).SetBasis(decision.basis).SetDigest(decision.proof).SetCreatedAt(g.now)
	if c.Principal != "" {
		b.SetPrincipalKey(c.Principal)
	}
	return b.Save(ctx)
}

// saveDecision 以待核原版本原子写入决定，不能覆盖其他已处理结果。
func (g *mirrorGroup) saveDecision(ctx context.Context, tx *ent.Tx, row *mirrorLoaded, proofID int64) error {
	c := row.input.Checker
	b := tx.HcmPerReview.UpdateOne(row.review).Where(hcmperreview.Version(row.input.Revision.Expected), hcmperreview.State("PENDING"), hcmperreview.ProofIDIsNil()).
		SetState(g.verdict.state).SetVerdict(g.verdict.state).SetProofID(proofID).SetCheckMemberID(c.Member).SetCheckBindingID(c.Binding).
		SetCheckActorKey(c.Actor).SetCheckCommandID(c.Command).SetDecidedAt(g.now).AddVersion(1).SetUpdatedAt(g.now)
	if c.Principal != "" {
		b.SetCheckPrincipalKey(c.Principal)
	}
	if err := b.Exec(ctx); err != nil {
		return mirrorConflict(err)
	}
	if err := g.saveLines(ctx, tx, row); err != nil {
		return err
	}
	return g.saveRevision(ctx, tx, row)
}

// saveLines 同一修订批量写入，行号与原版本必须成对匹配，少更新任一行都拒绝。
func (g *mirrorGroup) saveLines(ctx context.Context, tx *ent.Tx, row *mirrorLoaded) error {
	versions := make(map[int64][]int64)
	for _, line := range row.lines {
		versions[line.Version] = append(versions[line.Version], line.ID)
	}
	// 同一版本用 ID 集合匹配，避免逐行发命令或交叉借用行版本。
	filter := make([]predicate.HcmPerImportLine, 0, len(versions))
	for version, ids := range versions {
		filter = append(filter, hcmperimportline.And(hcmperimportline.Version(version), hcmperimportline.IDIn(ids...)))
	}
	n, err := tx.HcmPerImportLine.Update().Where(hcmperimportline.TenantID(g.tenant()), hcmperimportline.RevisionID(row.revision.ID),
		hcmperimportline.ReviewID(row.review.ID), hcmperimportline.State("PENDING"), hcmperimportline.Or(filter...)).
		SetState(g.verdict.state).AddVersion(1).SetUpdatedAt(g.now).Save(ctx)
	if err == nil && n != len(row.lines) {
		return flow.ErrConflict
	}
	return mirrorConflict(err)
}

// saveRevision 核对只更新原镜像，不生成执行或业务行。
func (g *mirrorGroup) saveRevision(ctx context.Context, tx *ent.Tx, row *mirrorLoaded) error {
	r := row.revision
	u := tx.HcmRevision.UpdateOne(r).Where(hcmrevision.Version(row.input.Revision.Expected), hcmrevision.ApprovalState("PENDING"), hcmrevision.CurrentStep(1)).
		SetApprovalState(g.verdict.state).ClearCurrentStep().SetDecidedAt(g.now).AddVersion(1).SetUpdatedAt(g.now)
	if g.verdict.state == "RETURNED" {
		u.SetDecisionReason(g.verdict.reason)
	}
	return mirrorConflict(u.Exec(ctx))
}

// mirrorConflict 只归一版本或约束冲突，数据库故障保留给外层分类。
func mirrorConflict(err error) error {
	if ent.IsConstraintError(err) || ent.IsNotFound(err) {
		return flow.ErrConflict
	}
	return err
}
