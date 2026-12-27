// 全组共享一个核对摘要，各镜像分别保留可回查的证据和决定。
package perstore

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
)

// commit 先形成共享摘要，再逐镜像写证据和条件更新，任一失败由调用事务回滚。
func (g *mirrorGroup) commit(ctx context.Context, tx *ent.Tx, now time.Time) (string, error) {
	proof, basis, err := g.proof()
	if err != nil {
		return "", err
	}
	if now.IsZero() {
		return "", flow.ErrConflict
	}
	for i := range g.rows {
		if err := g.commitMirror(ctx, tx, &g.rows[i], proof, basis, now); err != nil {
			return "", err
		}
	}
	return proof, nil
}

// proof 只摘要稳定引用和授权凭据，不把自然人或业务原文写入证据。
func (g *mirrorGroup) proof() (string, []byte, error) {
	type authorityProof struct {
		Action string       `json:"action"`
		Basis  string       `json:"basis"`
		Areas  []MirrorArea `json:"areas"`
	}
	type mirrorProof struct {
		Ref     MirrorRevision `json:"ref"`
		Maker   authorityProof `json:"maker"`
		Checker authorityProof `json:"checker"`
	}
	var rows []mirrorProof
	for _, row := range g.rows {
		rows = append(rows, mirrorProof{Ref: row.input.Revision,
			Maker:   authorityProof{Action: row.input.Maker.Action, Basis: row.input.Maker.Basis, Areas: row.input.Maker.Areas},
			Checker: authorityProof{Action: row.input.Checker.Action, Basis: row.input.Checker.Basis, Areas: row.input.Checker.Areas}})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return "", nil, err
	}
	basis, err := json.Marshal(map[string]any{"group": g.group(), "mirrors": rows})
	return digest(raw), basis, err
}

// commitMirror 证据、核对决定和修订进度均绑定原版本。
func (g *mirrorGroup) commitMirror(ctx context.Context, tx *ent.Tx, row *mirrorLoaded, proof string, basis []byte, at time.Time) error {
	evidence, err := g.createProof(ctx, tx, row, proof, basis, at)
	if err != nil {
		return err
	}
	return g.saveDecision(ctx, tx, row, evidence.ID, at)
}

// createProof 各账套保存自己的证据行，摘要与全组一致。
func (g *mirrorGroup) createProof(ctx context.Context, tx *ent.Tx, row *mirrorLoaded, proof string, basis []byte, now time.Time) (*ent.HcmPerEvidence, error) {
	c := row.input.Checker
	b := tx.HcmPerEvidence.Create().SetTenantID(row.input.Revision.Tenant).SetBookID(row.input.Revision.Book).
		SetMemberID(c.Member).SetBindingID(c.Binding).SetActorKey(c.Actor).SetCommandID(c.Command).SetRevisionID(row.input.Revision.Revision).
		SetEventKey("REVIEW").SetEdition(1).SetBasis(basis).SetDigest(proof).SetCreatedAt(now)
	if c.Principal != "" {
		b.SetPrincipalKey(c.Principal)
	}
	return b.Save(ctx)
}

// saveDecision 以待核原版本原子写入决定，不能覆盖其他已处理结果。
func (g *mirrorGroup) saveDecision(ctx context.Context, tx *ent.Tx, row *mirrorLoaded, proofID int64, at time.Time) error {
	c := row.input.Checker
	b := tx.HcmPerReview.UpdateOne(row.review).Where(hcmperreview.Version(row.input.Revision.Expected), hcmperreview.State("PENDING"), hcmperreview.ProofIDIsNil()).
		SetState("APPROVED").SetVerdict("APPROVED").SetProofID(proofID).SetCheckMemberID(c.Member).SetCheckBindingID(c.Binding).
		SetCheckActorKey(c.Actor).SetCheckCommandID(c.Command).SetDecidedAt(at).AddVersion(1).SetUpdatedAt(at)
	if c.Principal != "" {
		b.SetCheckPrincipalKey(c.Principal)
	}
	if err := b.Exec(ctx); err != nil {
		return mirrorConflict(err)
	}
	if err := g.saveLines(ctx, tx, row, at); err != nil {
		return err
	}
	return g.saveRevision(ctx, tx, row, at)
}

// saveLines 同一修订的全部来源行按各自原版本一起完成。
func (g *mirrorGroup) saveLines(ctx context.Context, tx *ent.Tx, row *mirrorLoaded, at time.Time) error {
	for _, line := range row.lines {
		err := tx.HcmPerImportLine.UpdateOne(line).Where(hcmperimportline.Version(line.Version), hcmperimportline.State("PENDING"), hcmperimportline.ReviewID(row.review.ID)).
			SetState("APPROVED").AddVersion(1).SetUpdatedAt(at).Exec(ctx)
		if err != nil {
			return mirrorConflict(err)
		}
	}
	return nil
}

// saveRevision 核对通过只更新原镜像，不生成执行或业务行。
func (g *mirrorGroup) saveRevision(ctx context.Context, tx *ent.Tx, row *mirrorLoaded, at time.Time) error {
	r := row.revision
	err := tx.HcmRevision.UpdateOne(r).Where(hcmrevision.Version(row.input.Revision.Expected), hcmrevision.ApprovalState("PENDING"), hcmrevision.CurrentStep(1)).
		SetApprovalState("APPROVED").ClearCurrentStep().SetDecidedAt(at).AddVersion(1).SetUpdatedAt(at).Exec(ctx)
	return mirrorConflict(err)
}

// mirrorConflict 只归一版本或约束冲突，数据库故障保留给外层分类。
func mirrorConflict(err error) error {
	if ent.IsConstraintError(err) || ent.IsNotFound(err) {
		return flow.ErrConflict
	}
	return err
}
