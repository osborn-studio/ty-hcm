// 在同一事务内分配明细号、写工作交接和投递意图，借助 0007 的延迟外键互相校验。
package data

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// save 所有新行按批写入，不在日期循环内查询或提交。
func (b followupBatch) save(ctx context.Context, tx *ent.Tx) ([]int64, error) {
	if len(b.fresh) == 0 {
		return b.ids, nil
	}
	if err := b.supersede(ctx, tx); err != nil {
		return nil, err
	}
	if err := b.allocate(ctx, tx); err != nil {
		return nil, err
	}
	// 工作交接先取真实主键，不能拿跟进号代替交接号。
	if err := b.makeHandoffs(ctx, tx); err != nil {
		return nil, err
	}
	return b.writeItems(ctx, tx)
}

// writeItems 回填真实工作交接后再写明细、投递与证据。
func (b followupBatch) writeItems(ctx context.Context, tx *ent.Tx) ([]int64, error) {
	rows := make([]*ent.HcmPerFollowupCreate, 0, len(b.fresh))
	for _, f := range b.fresh {
		rows = append(rows, b.request.followupRow(tx, f))
	}
	if err := tx.HcmPerFollowup.CreateBulk(rows...).Exec(ctx); err != nil {
		return nil, err
	}
	if err := b.record(ctx, tx); err != nil {
		return nil, err
	}
	return b.ids, nil
}

// allocate 仅预取原表的数据库序列值，禁止用最大行号加一。
func (b followupBatch) allocate(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	err := tx.HcmTenantGuard.Query().Modify(func(s *sql.Selector) {
		s.SelectExpr(sql.Expr("nextval(pg_get_serial_sequence('hcm_per_followup','id'))")).
			FromExpr(sql.ExprFunc(func(w *sql.Builder) { w.WriteString("generate_series(1,").Arg(len(b.fresh)).WriteString(")") }))
	}).Scan(ctx, &ids)
	if err != nil {
		return err
	}
	return b.assignIDs(ids)
}

// assignIDs 对照申请顺序回填持久行号。
func (b followupBatch) assignIDs(ids []int64) error {
	var err error
	if len(ids) != len(b.fresh) {
		return roles.ErrConflict
	}
	// 每个日期独立取得持久行号。
	for i, f := range b.fresh {
		f.id, b.ids[f.pos] = ids[i], ids[i]
		f.source, f.key, err = perstore.FollowupKeys(f.id)
		if err != nil {
			return err
		}
	}
	return nil
}

// makeHandoffs 只在工作存在且需要投递时创建交接。
func (b followupBatch) makeHandoffs(ctx context.Context, tx *ent.Tx) error {
	if b.request.routing() != "WORK" {
		return nil
	}
	rows := make([]*ent.HcmPerHandoffCreate, 0, len(b.fresh))
	for _, f := range b.fresh {
		rows = append(rows, b.request.handoffRow(tx, f))
	}
	saved, err := tx.HcmPerHandoff.CreateBulk(rows...).Save(ctx)
	if err != nil {
		return err
	}
	return b.assignHandoffs(saved)
}

// assignHandoffs 校验回写数量和指令。
func (b followupBatch) assignHandoffs(saved []*ent.HcmPerHandoff) error {
	if len(saved) != len(b.fresh) {
		return roles.ErrConflict
	}
	// 校验批量回写顺序，防止跨日错配。
	for i, h := range saved {
		if h.InstructionKey != b.fresh[i].key || h.ID <= 0 {
			return roles.ErrConflict
		}
		b.fresh[i].handoff = h.ID
	}
	return nil
}

// handoffRow 逐日工资结清不能绕过核准依据冒充已单发。
func (q FollowupRequest) handoffRow(tx *ent.Tx, f *dailyFollowup) *ent.HcmPerHandoffCreate {
	kind := q.Source.Kind
	if kind == "PAY" {
		kind = "SETTLEMENT"
	}
	h := tx.HcmPerHandoff.Create().SetTenantID(q.Source.TenantID).SetBookID(q.BookID).SetRevisionID(q.RevisionID).
		SetEmploymentID(q.EmploymentID).SetKind(kind).SetOwnerKey(strconv.FormatInt(q.OwnerMember, 10)).SetState("PENDING").
		SetSourceItem(f.source).SetInstructionKey(f.key).SetPeriodKey(f.day.Period).SetFormatCode("PER_DAY").
		SetFollowupID(f.id).SetPayloadRef(q.payload(f.day.Period))
	// 工作前件和原单发依据须分别赋值。
	if f.previous > 0 {
		h.SetPriorID(f.previous)
	}
	if q.Change != nil && q.Change.PaidBasis > 0 {
		h.SetKind("ADJUST").SetPaidBasisID(q.Change.PaidBasis)
	}
	return h
}

// followupRow 首版不引用无关的原报到交接或月件。
func (q FollowupRequest) followupRow(tx *ent.Tx, f *dailyFollowup) *ent.HcmPerFollowupCreate {
	s := q.Source
	row := tx.HcmPerFollowup.Create().SetID(f.id).SetTenantID(s.TenantID).SetBookID(q.BookID).SetCaseID(q.CaseID).SetRevisionID(q.RevisionID).
		SetCompanyKey(q.Company).SetSubjectKey(q.Subject).SetEpisodeKey(s.Episode).SetOriginLineKey(s.Origin).SetItemKey(f.day.Item).
		SetKind(s.Kind).SetRouting(q.routing()).SetEdition(1).SetOwnerMember(q.OwnerMember).SetProofRef(q.Proof).SetStatus("PENDING").
		SetNillableFromDay(f.day.From).SetNillableUntilDay(f.day.Until)
	// 只写真正可追溯的关联。
	if q.ArrivalID > 0 {
		row.SetArrivalID(q.ArrivalID)
	}
	if q.EmploymentID > 0 {
		row.SetEmploymentID(q.EmploymentID)
	}
	if f.handoff > 0 {
		row.SetHandoffID(f.handoff)
	}
	return q.linkPrior(row, f)
}

// linkPrior 逐版跟进和交接前件使用不同的主键空间。
func (q FollowupRequest) linkPrior(row *ent.HcmPerFollowupCreate, f *dailyFollowup) *ent.HcmPerFollowupCreate {
	if f.prior != nil {
		row.SetPriorID(f.prior.ID).SetEdition(f.prior.Edition + 1)
	}
	if q.Change != nil {
		row.SetCorrectionKey(q.Change.Key)
	}
	return row
}

// record 事务提交时逐项核实跟进、证据和投递意图。
func (b followupBatch) record(ctx context.Context, tx *ent.Tx) error {
	var proofs []*ent.HcmPerEvidenceCreate
	var deliveries []*ent.HcmPerDeliveryCreate
	for _, f := range b.fresh {
		proof, digest, err := b.request.issueProof(tx, f)
		if err != nil {
			return err
		}
		proofs = append(proofs, proof)
		// 人工跟进不生成外部副作用。
		if b.request.Target != "" {
			deliveries = append(deliveries, b.request.deliveryRow(tx, f, digest))
		}
	}
	return writeFollowupProofs(ctx, tx, proofs, deliveries)
}

// writeFollowupProofs 人工项只落证据，不构造空指令。
func writeFollowupProofs(ctx context.Context, tx *ent.Tx, proofs []*ent.HcmPerEvidenceCreate, deliveries []*ent.HcmPerDeliveryCreate) error {
	if err := tx.HcmPerEvidence.CreateBulk(proofs...).Exec(ctx); err != nil {
		return err
	}
	if len(deliveries) == 0 {
		return nil
	}
	return tx.HcmPerDelivery.CreateBulk(deliveries...).Exec(ctx)
}

// deliveryRow 入队不表示已投递或已结清。
func (q FollowupRequest) deliveryRow(tx *ent.Tx, f *dailyFollowup, digest string) *ent.HcmPerDeliveryCreate {
	return tx.HcmPerDelivery.Create().SetTenantID(q.Source.TenantID).SetBookID(q.BookID).SetCommandID(q.Actor.Command).
		SetRevisionID(q.RevisionID).SetFollowupID(f.id).SetKind("HANDOFF").SetTargetRef(q.Target).SetInstructionKey(f.key).
		SetPayloadDigest(digest).SetState("PENDING").SetNextAt(q.At)
}

// issueProof 摘要绑定原始来源、版本、控制引用和投递目标，不包含工资、姓名或卡证。
func (q FollowupRequest) issueProof(tx *ent.Tx, f *dailyFollowup) (*ent.HcmPerEvidenceCreate, string, error) {
	edition := int64(1)
	if f.prior != nil {
		edition = f.prior.Edition + 1
	}
	basis, err := q.basis(f, edition)
	if err != nil {
		return nil, "", err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(basis))
	proof := q.ownerEvidence(tx).SetTenantID(q.Source.TenantID).SetBookID(q.BookID).SetRevisionID(q.RevisionID).
		SetFollowupID(f.id).SetEdition(edition).SetEventKey(f.key).SetProofKind("REGISTER").SetProofKey(f.key).SetBasis(basis).SetDigest(digest)
	return proof, digest, nil
}

// ownerEvidence 登记证据记录责任人的当时身份，命令仍关联本次登记操作。
func (q FollowupRequest) ownerEvidence(tx *ent.Tx) *ent.HcmPerEvidenceCreate {
	return tx.HcmPerEvidence.Create().SetMemberID(q.OwnerMember).SetBindingID(q.OwnerBinding).SetActorKey(q.OwnerKey).SetCommandID(q.Actor.Command)
}

// evidence 只采用上层核准的实际经办人。
func (a FollowupActor) evidence(tx *ent.Tx) *ent.HcmPerEvidenceCreate {
	return tx.HcmPerEvidence.Create().SetMemberID(a.Member).SetBindingID(a.Binding).SetActorKey(a.Key).SetCommandID(a.Command)
}

// basis 重传也要逐日核对原来采用的差额、核准更正和实际投递目标。
func (q FollowupRequest) basis(f *dailyFollowup, edition int64) ([]byte, error) {
	return json.Marshal(map[string]any{"source": f.source, "instruction": f.key, "item": f.day.Item, "day": f.day.Period, "edition": edition,
		"legacy": q.Legacy[f.day.Period], "change": q.Change, "proof": q.Proof, "target": q.Target, "revision": q.RevisionID,
		"work": q.EmploymentID, "arrival": q.ArrivalID,
		"owner": map[string]any{"member": q.OwnerMember, "binding": q.OwnerBinding, "key": q.OwnerKey},
		"actor": map[string]any{"member": q.Actor.Member, "binding": q.Actor.Binding, "key": q.Actor.Key}})
}

// samePayload 报到类没有交接行，也必须通过不可变投递摘要验明原义。
func (q FollowupRequest) samePayload(f *ent.HcmPerFollowup, d *ent.HcmPerDelivery) bool {
	if d == nil || d.TargetRef != q.Target {
		return false
	}
	src, key, err := perstore.FollowupKeys(f.ID)
	if err != nil || d.InstructionKey != key {
		return false
	}
	// 使用原持久行号和版次还原摘要。
	day := perstore.FollowupDay{Item: f.ItemKey, Period: followupPeriod(f)}
	raw, err := q.basis(&dailyFollowup{day: day, source: src, key: key}, f.Edition)
	return err == nil && d.PayloadDigest == fmt.Sprintf("%x", sha256.Sum256(raw))
}
