// 已核准的月份按原批复算签发依据。外部采用结果由交接回执判定，此处只校验原件是否一致。
package directory

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersliceproof"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// payrollSigning 仅接收同一已获权签发事务的原批、原快照和批量核过的批准依据。
type payrollSigning struct {
	batch    *ent.HcmPerBatch               // 受理原单
	snapshot string                         // 不可变内容引用
	months   []PayrollMonth                 // 每份雇佣的完整核算月
	sources  map[string]*payrollExportSlice // 预检行摘要对应的真实段和原件
}

// proofs 在已取得任务锁并重验授权的签发事务中执行。核对已采用版本时绝不补写。
func (c payrollSigning) proofs(ctx context.Context, tx *ent.Tx, replay bool) error {
	b := c.batch
	if tx == nil || b == nil || b.ID <= 0 || b.Kind != "PAYROLL" || !payrollExportRef(c.snapshot) {
		return roles.ErrConflict
	}
	rows, e := tx.HcmPerSlice.Query().Where(hcmperslice.TenantID(b.TenantID), hcmperslice.BookID(b.BookID), hcmperslice.BatchID(b.ID)).All(ctx)
	if e != nil {
		return e
	}
	// 全部原片重算成功后再决定只读核对或追加证据。
	proofs, e := c.rebuild(rows)
	if e != nil {
		return e
	}
	if replay {
		return c.verify(ctx, tx, proofs)
	}
	return appendPayrollProofs(ctx, tx, proofs)
}

// rebuild 每个受理行与月度重算行一一对应，少行、多行和同片重复均拒绝。
func (c payrollSigning) rebuild(rows []*ent.HcmPerSlice) ([]*ent.HcmPerSliceProof, error) {
	index, e := c.index()
	if e != nil || len(rows) == 0 || len(rows) != len(index) || len(index) != len(c.sources) {
		return nil, roles.ErrConflict
	}
	out := make([]*ent.HcmPerSliceProof, 0, len(rows))
	// 每个行摘要只能匹配一份实际签发片，重复引用亦须拒绝。
	for _, row := range rows {
		r, ok := index[row.RowDigest]
		a := c.sources[row.RowDigest]
		if !ok || row.SnapshotRef != c.snapshot || !a.matchesSlice(row, r) {
			return nil, roles.ErrConflict
		}
		proof, e := sliceEvidence(row, r, a.revision.ID)
		if e != nil {
			return nil, e
		}
		out = append(out, proof)
		delete(index, row.RowDigest)
	}
	return out, nil
}

// index 来源取自服务端已核准的逐月投影，重新计算完整片界和摘要。
func (c payrollSigning) index() (map[string]PaySlice, error) {
	index := map[string]PaySlice{}
	for _, p := range c.months {
		if p.Tenant != c.batch.TenantID || p.Book != c.batch.BookID || p.Month != c.months[0].Month || p.Zone != c.months[0].Zone {
			return nil, roles.ErrConflict
		}
		rows, e := p.Preview()
		if e != nil {
			return nil, e
		}
		// 重算的每一片都要对回原工作和物理段。
		for _, r := range rows {
			a := c.sources[r.Digest]
			if !a.matchesPost(p.Job, r) || index[r.Digest].Digest != "" {
				return nil, roles.ErrConflict
			}
			index[r.Digest] = r
		}
	}
	return index, nil
}

// matchesPost 对回任职段的物理行和支援派出段，不能仅核段号文本。
func (a *payrollExportSlice) matchesPost(job int64, r PaySlice) bool {
	if a == nil || a.segment == nil || a.segment.EmploymentID != job || a.segment.ID != r.segmentID {
		return false
	}
	parent := a.segment.ParentID
	return parent == nil && r.Parent == 0 || parent != nil && r.Parent > 0 && *parent == r.Parent
}

// matchesSlice 保留原入口的段、原单、实际依据和有效期校验，再逐一核绑定及来源版本。
func (a *payrollExportSlice) matchesSlice(row *ent.HcmPerSlice, r PaySlice) bool {
	span := orgfacts.Period{From: r.Period.From, Until: r.Period.Until}
	if a == nil || a.part != span || !a.validIdentity(row.TenantID, row.BookID) || !a.validSpan(span) {
		return false
	}
	s := a.segment
	// 原单修订、段版本和期间须与当前复核的签发片完全一致。
	if row.ID <= 0 || row.PrimaryBookID != a.bookID || row.SegmentID != s.ID || row.SegmentVersion != s.Version ||
		s.SegmentNo != r.Segment || s.Kind != r.Kind || a.revision.BookID != row.BookID || row.SourceRef != payrollExportSource(a.revision) ||
		rosterSpan(row.FromDay, &row.UntilDay) != span {
		return false
	}
	var ids []int64
	if json.Unmarshal(row.BasisIds, &ids) != nil || !slices.Equal(ids, a.basisIDs) {
		return false
	}
	return a.sameBasis(r)
}

// sameBasis 本段实际批准行与覆盖本片的核准引用逐行相等，不能混入父段和范围行。
func (a *payrollExportSlice) sameBasis(r PaySlice) bool {
	ids := slices.Clone(r.BasisIDs)
	slices.Sort(ids)
	if !slices.Equal(ids, a.basisIDs) || len(ids) != len(a.basis) {
		return false
	}
	rows := map[int64]*ent.HcmPerBasis{}
	for _, v := range a.basis {
		rows[v.ID] = v
	}
	return matchesBasisSources(rows, r.Sources)
}

// matchesBasisSources 工作期间与范围另存。每条批准依据必须且只能被使用一次。
func matchesBasisSources(rows map[int64]*ent.HcmPerBasis, sources []PayAxis) bool {
	for _, v := range sources {
		switch v.Name {
		case "STAFF", "STATUS", "RELATION", "PAY_BASIS", "SCOPE":
			continue
		}
		b := rows[v.ID]
		if b == nil || v.Version != b.SourceVersion || v.Revision != b.RevisionID || v.Digest != b.Digest {
			return false
		}
		delete(rows, v.ID)
	}
	return len(rows) == 0
}

// sliceReference 只持有可供复核的类型、十进制行号、修订、版本和摘要。
type sliceReference struct {
	Kind     string // 引用类别
	Row      string // 实际行号
	Revision string // 批准修订
	Version  string // 采用版本
	Digest   string // 依据摘要
}

// references 去除所有工资、身份和组织原值，供签发与历史复核共用。
func references(rows []PayAxis) []sliceReference {
	out := make([]sliceReference, 0, len(rows))
	for _, v := range rows {
		out = append(out, sliceReference{v.Name, payrollID(v.ID), payrollID(v.Revision), payrollID(v.Version), v.Digest})
	}
	return out
}

// sliceEvidence 将工作主号、待遇行和原单分别落在受外键保护的专列，父段依据单独留存。
func sliceEvidence(s *ent.HcmPerSlice, r PaySlice, revision int64) (*ent.HcmPerSliceProof, error) {
	var use int64
	for _, v := range r.Sources {
		if v.Name == "STAFF" {
			use = v.ID
		}
	}
	src := struct {
		Rows       []sliceReference // 工作、责任、范围和本段依据
		Parent     string           // 仅支援有父段
		ParentRows []sliceReference // 派出岗依据
	}{references(r.Sources), payrollID(r.Parent), references(r.ParentSources)}
	raw, e := json.Marshal(src)
	if e != nil {
		return nil, e
	}
	digest := orgDigest(s.TenantID, s.BookID, s.BatchID, s.ID, s.SegmentID, s.SegmentVersion, s.SourceRef, s.SnapshotRef, r.Digest, r.PayID, use, revision, src)
	return &ent.HcmPerSliceProof{TenantID: s.TenantID, BookID: s.BookID, SliceID: s.ID, PayID: r.PayID, UseID: use, RevisionID: revision, SourceRows: raw, BasisDigest: digest}, nil
}

// appendPayrollProofs 先完成整批内存核对，使用原签发事务分块追加，任一错误交由事务整体回滚。
func appendPayrollProofs(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSliceProof) error {
	creates := make([]*ent.HcmPerSliceProofCreate, 0, len(rows))
	for _, v := range rows {
		creates = append(creates, tx.HcmPerSliceProof.Create().SetTenantID(v.TenantID).SetBookID(v.BookID).SetSliceID(v.SliceID).
			SetPayID(v.PayID).SetUseID(v.UseID).SetRevisionID(v.RevisionID).SetSourceRows(v.SourceRows).SetBasisDigest(v.BasisDigest))
	}
	for chunk := range slices.Chunk(creates, payrollExportChunk) {
		if e := tx.HcmPerSliceProof.CreateBulk(chunk...).Exec(ctx); e != nil {
			return e
		}
	}
	return nil
}

// verify 原批已签版本只能整体复核，禁止把缺证视为确认未采用。
func (c payrollSigning) verify(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSliceProof) error {
	ids := make([]int64, 0, len(rows))
	index := map[int64]*ent.HcmPerSliceProof{}
	for _, v := range rows {
		ids = append(ids, v.SliceID)
		index[v.SliceID] = v
	}
	got, e := tx.HcmPerSliceProof.Query().Where(hcmpersliceproof.TenantID(c.batch.TenantID), hcmpersliceproof.BookID(c.batch.BookID),
		hcmpersliceproof.SliceIDIn(ids...)).All(ctx)
	if e != nil {
		return e
	}
	return equalPayrollProofs(index, got)
}

// equalPayrollProofs 全部已签行必须与原工作、原版金额、核算依据和原单逐项吻合。
func equalPayrollProofs(index map[int64]*ent.HcmPerSliceProof, got []*ent.HcmPerSliceProof) error {
	for _, v := range got {
		r := index[v.SliceID]
		if r == nil || r.BasisDigest != v.BasisDigest || r.UseID != v.UseID || r.PayID != v.PayID || r.RevisionID != v.RevisionID || !sameReferences(r.SourceRows, v.SourceRows) {
			return roles.ErrConflict
		}
		delete(index, v.SliceID)
	}
	if len(index) != 0 {
		return roles.ErrConflict
	}
	return nil
}

// sameReferences 数据库存储会调整对象键顺序，清单全为文本，不经浮点数处理行号。
func sameReferences(a, b jsontext.Value) bool {
	return a.Canonicalize() == nil && b.Canonicalize() == nil && bytes.Equal(a, b)
}
