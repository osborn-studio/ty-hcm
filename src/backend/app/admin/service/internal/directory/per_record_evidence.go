// 合拆只冻结确认类别、逐份结论与原归属引用，不带出证明原文或临时证件号码。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/per"
)

// pairEvidence 受理凭据保留实际核对的两份依据，后续按批准修订反查。
type pairEvidence struct {
	From     ResolutionFile    // 转出侧核对及差异结论
	To       ResolutionFile    // 保留侧核对及差异结论
	Selected int64             // 经核定可用的原引用，零表示不选号
	Traces   []ResolutionTrace // 资料版本及用途的前后引用
	Plan     ResolutionPlan    // 核准公司主号、现卡和证件待补
}

// evidence 不包含临时输入、证明正文或授权内容。
func (z *recordCheck) evidence() pairEvidence {
	k := z.check
	return pairEvidence{From: k.From, To: k.To, Selected: k.Selected, Traces: k.Traces, Plan: z.plan}
}

// decide 逐份核认，原件仍可用时必须使用该次办理的核看凭据。
func (z *recordCheck) decide(in *api.RecordPairReview, write bool) error {
	k := &z.check
	if err := z.parties(); err != nil {
		return err
	}
	if err := z.originals(in, write); err != nil {
		return err
	}
	if err := z.compare(in); err != nil {
		return err
	}
	if err := z.confirm(in); err != nil {
		return err
	}
	// 已在 prepare 核过前件和管理交接，互斥由原审批在同笔事务再次核定。
	k.clearance = clearPair
	z.plan = k.Review()
	if z.plan.State != "READY" {
		return ErrConflict
	}
	return nil
}

// compare 先查当前授权，再按双方的实际标记比对一次；销毁全部临时号码。
func (z *recordCheck) compare(in *api.RecordPairReview) error {
	k := &z.check
	if !k.needsProof() {
		if in.DocumentKind != "" || in.TemporaryNumber != "" {
			return ErrInvalid
		}
		return nil
	}
	raw := []byte(in.TemporaryNumber)
	defer clear(raw)
	in.TemporaryNumber = ""
	if len(raw) == 0 || len(raw) > 256 || in.DocumentKind == "" {
		return ErrInvalid
	}
	return z.compareSides(in.DocumentKind, raw)
}

// compareSides 只从原档读取两份标记，不解封旧号。
func (z *recordCheck) compareSides(kind string, raw []byte) error {
	k := &z.check
	m := data.ResolutionMarkers{Store: z.nameStore(), Kind: kind}
	pair := data.ResolutionPair{Tenant: k.Tenant, From: k.From.ID, To: k.To.ID, Kind: k.Kind}
	compare, err := m.Compare(z.ctx, z.Tx, pair)
	if err != nil {
		return err
	}
	k.From.Marker, k.To.Marker = compare(k.From.ID, raw), compare(k.To.ID, raw)
	return nil
}

// confirm 两份均由实际办理人确认。终审不能修改原经办选定的号码或资料归属。
func (z *recordCheck) confirm(in *api.RecordPairReview) error {
	k := &z.check
	if err := z.selectDocument(in.Selected); err != nil {
		return err
	}
	if k.Step == "DRAFT" {
		k.From.Verified, k.To.Verified = in.From.Verified, in.To.Verified
	} else {
		if err := z.matchSubmission(in); err != nil {
			return err
		}
	}
	applyConclusion(&k.From, in.From)
	applyConclusion(&k.To, in.To)
	return nil
}

// matchSubmission 只认已冻结方向和原号，终审须独立核实正确性。
func (z *recordCheck) matchSubmission(in *api.RecordPairReview) error {
	k := &z.check
	old, err := z.readEvidence(z.row.ID, "SUBMITTER")
	if err != nil {
		return err
	}
	if old.Selected != k.Selected || orgDigest(old.Traces) != orgDigest(k.Traces) {
		return ErrConflict
	}
	k.From.Verified, k.To.Verified = old.From.Verified, old.To.Verified
	k.From.Confirmed, k.To.Confirmed = in.From.Verified, in.To.Verified
	if old.From.Correct != in.From.Correct || old.To.Correct != in.To.Correct {
		return ErrConflict
	}
	return nil
}

// applyConclusion 临时输入只能产生标记结论，不能复制为现值。
func applyConclusion(f *ResolutionFile, p *api.RecordSideProof) {
	f.Register, f.History, f.LinkProof = p.Register, p.History, p.LinkProof
	f.Changed, f.ChangeProof, f.Correct = p.Changed, p.ChangeProof, p.Correct
}

// selectDocument 拆回不重选号码。仅合并记录必须明确选择，不能省略。
func (z *recordCheck) selectDocument(choice string) error {
	k := &z.check
	if k.Kind == "SPLIT" && choice == "" || k.Kind == "MERGE" && choice == "RECORD_ONLY" {
		return nil
	}
	if k.Kind != "MERGE" {
		return ErrInvalid
	}
	// 用档案方向选可用版本，禁止提交资料主键。
	f, ok := map[string]ResolutionFile{"FROM": k.From, "TO": k.To}[choice]
	if !ok || f.Document <= 0 || f.Use != "AVAILABLE" {
		return ErrConflict
	}
	k.Selected = f.Document
	return nil
}

// freezePair 先以同一命令关联实际参与，再分别冻结授权和核实记录。
func (t *approvalTicket) freezePair(c *ent.HcmCommand) error {
	if t.pairReview == nil {
		return nil
	}
	z := t.pair
	a := ProfileArchive{Ctx: t.ctx, Tx: t.Tx}
	g, role := z.check.Maker, "SUBMITTER"
	if c.ActionCode == "PER_APPROVE" {
		g, role = z.check.Approver, "APPROVER"
	}
	if err := a.Freeze(z.approvalKey(), c.ID, g); err != nil {
		return err
	}
	return z.writeEvidence(c.ID, g, role)
}

// writeEvidence 以实际办理人与同一命令记载核验时刻和逐项归属版本。
func (z *recordCheck) writeEvidence(cmd int64, g per.ProfileGrant, role string) error {
	proof := z.evidence()
	raw, err := json.Marshal(proof)
	if err != nil {
		return err
	}
	r := z.Tx.HcmPerEvidence.Create().SetTenantID(z.q.Tenant).SetBookID(z.q.Book).SetRevisionID(z.row.ID).
		SetCommandID(cmd).SetEventKey("PAIR_" + role).SetEdition(1).SetBasis(raw).SetDigest(orgDigest(proof)).
		SetActorKey(g.Actor).SetMemberID(g.Member).SetBindingID(g.Binding)
	if g.Principal != "" {
		r.SetPrincipalKey(g.Principal)
	}
	return r.Exec(z.ctx)
}

// readEvidence 仅从该修订的实际结论读取原归属。不允许用本次经办材料回填旧件。
func (z *recordCheck) readEvidence(rev int64, role string) (pairEvidence, error) {
	var result pairEvidence
	r, err := z.Tx.HcmPerEvidence.Query().Where(e.TenantID(z.q.Tenant), e.BookID(z.q.Book), e.RevisionID(rev), e.EventKey("PAIR_"+role), e.Edition(1)).Only(z.ctx)
	if ent.IsNotFound(err) {
		return result, ErrConflict
	}
	if err != nil {
		return result, err
	}
	if json.Unmarshal(r.Basis, &result) != nil || orgDigest(result) != r.Digest {
		return result, ErrConflict
	}
	return result, nil
}
