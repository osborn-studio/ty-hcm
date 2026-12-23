// 工资签发按排序后的行指针保存真实切片依据，并批量写入不可变名册切片。
package directory

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// payrollExportChunk 控制单条批量语句的行数和参数量。
const payrollExportChunk = 800

// payrollExportSlice 冻结一个获权行对应的真实段、原单、依据和月内区间。
type payrollExportSlice struct {
	segment  *ent.HcmPerSegment // 实际任职段及采用版本
	revision *ent.HcmRevision   // 任职段的实际批准修订
	basis    []*ent.HcmPerBasis // 完整覆盖本片的核准依据
	basisIDs []int64            // 排序去重后的数字依据编号
	part     orgfacts.Period    // 月内有限半开交集
	bookID   int64              // 本片唯一主核算账套
}

// collectExport 仅在携带快照时采集签发依据，普通首页预览不分配映射或复制依据。
func (c *payrollSlice) collectExport(row *api.PersonnelPayrollRow) {
	b := c.data.batch
	if b.request.Snapshot == "" {
		return
	}
	// 首次遇到快照行时建立行指针索引。
	if b.exportRows == nil {
		b.exportRows = make(map[*api.PersonnelPayrollRow]*payrollExportSlice)
	}
	segment := c.subject.segment
	revision := c.data.revisions[segment.RevisionID]
	b.exportRows[row] = &payrollExportSlice{segment: segment, revision: revision, basis: slices.Clone(c.basis),
		basisIDs: payrollExportBasisIDs(c.basis), part: c.part, bookID: c.bookID}
}

// persistExportSlices 先完整校验并构造全部行，再分块批量写入当前事务。
func (b *payrollBatch) persistExportSlices(row *ent.HcmPerBatch, snapshot string) error {
	if err := b.checkExportSlices(row, snapshot); err != nil {
		return err
	}
	builds, err := b.exportSliceBuilders(row, snapshot)
	if err != nil {
		return err
	}
	// 分块只限制单条语句规模，任一失败均由外层事务整体回滚。
	for chunk := range slices.Chunk(builds, payrollExportChunk) {
		if err = b.Tx.HcmPerSlice.CreateBulk(chunk...).Exec(b.ctx); err != nil {
			return err
		}
	}
	return nil
}

// checkExportSlices 只接受当前主核算账套中可采用的正式工资批次。
func (b *payrollBatch) checkExportSlices(row *ent.HcmPerBatch, snapshot string) error {
	if b == nil || row == nil || b.Tx == nil || b.request == nil {
		return roles.ErrInvalid
	}
	if row.ID <= 0 || row.Kind != "PAYROLL" || b.request.Snapshot == "" || !b.adoptable() {
		return roles.ErrConflict
	}
	// 批次企业和办理账套必须同时等于本次已核身份及主核算目标。
	if row.TenantID != b.access.q.Tenant || row.BookID != b.Actor.BookID {
		return roles.ErrForbidden
	}
	if len(b.exportRows) != len(b.items) || !slices.IsSortedFunc(b.items, payrollOrder) || !payrollExportRef(snapshot) {
		return roles.ErrConflict
	}
	return nil
}

// exportSliceBuilders 按已排序的完整行集生成连续行序，不在循环中访问数据库。
func (b *payrollBatch) exportSliceBuilders(batch *ent.HcmPerBatch, snapshot string) ([]*ent.HcmPerSliceCreate, error) {
	out := make([]*ent.HcmPerSliceCreate, len(b.items))
	for i, row := range b.items {
		build, err := b.exportSliceBuilder(batch, row, snapshot, i+1)
		if err != nil {
			return nil, err
		}
		out[i] = build
	}
	return out, nil
}

// exportSliceBuilder 将一行已核冻结依据映射为不可变切片记录。
func (b *payrollBatch) exportSliceBuilder(batch *ent.HcmPerBatch, row *api.PersonnelPayrollRow, snapshot string, ordinal int) (*ent.HcmPerSliceCreate, error) {
	e, err := b.checkedExportSlice(row)
	if err != nil {
		return nil, err
	}
	ids, err := json.Marshal(e.basisIDs)
	if err != nil {
		return nil, err
	}
	// 所有日期在 checkedExportSlice 中已验证，转换不会补造开放截止日。
	return b.Tx.HcmPerSlice.Create().SetTenantID(batch.TenantID).SetBookID(batch.BookID).SetBatchID(batch.ID).
		SetOrdinal(int32(ordinal)).SetSegmentID(e.segment.ID).SetSegmentVersion(e.segment.Version).
		SetFromDay(payrollTime(e.part.From)).SetUntilDay(payrollTime(e.part.Until)).SetPrimaryBookID(e.bookID).
		SetBasisIds(ids).SetSourceRef(payrollExportSource(e.revision)).SetRowDigest(row.Digest).SetSnapshotRef(snapshot), nil
}

// checkedExportSlice 核对行指针、真实来源、批准区间和全部受控字段边界。
func (b *payrollBatch) checkedExportSlice(row *api.PersonnelPayrollRow) (*payrollExportSlice, error) {
	e, ok := b.exportRows[row]
	if !ok || e == nil || !payrollExportDigest(row.Digest) {
		return nil, roles.ErrConflict
	}
	if !e.validIdentity(b.access.q.Tenant, b.target) || !e.validSpan(b.span) {
		return nil, roles.ErrConflict
	}
	// 排序后的输出行仍须与采集时的真实段、期间和主账套一致。
	if row.SegmentNo != e.segment.SegmentNo || row.MonthFirst != e.part.From ||
		row.MonthLast != payrollLast(e.part) || row.BookId != payrollID(e.bookID) {
		return nil, roles.ErrConflict
	}
	if !payrollExportRef(payrollExportSource(e.revision)) {
		return nil, roles.ErrConflict
	}
	return e, nil
}

// validIdentity 核对段、原单修订、主账套和依据数组的身份及数量边界。
func (e *payrollExportSlice) validIdentity(tenant, book int64) bool {
	s, r := e.segment, e.revision
	if s == nil || r == nil || e.bookID <= 0 || e.bookID != book || len(e.basisIDs) == 0 || len(e.basisIDs) > 512 {
		return false
	}
	if s.ID <= 0 || s.Version <= 0 || s.TenantID != tenant || s.ReplacedBy != nil {
		return false
	}
	return r.ID == s.RevisionID && r.CaseID > 0 && r.RevisionNo > 0 && r.Version > 0 &&
		r.TenantID == tenant && r.BookID == s.OriginBookID && r.ApprovalState == "APPROVED"
}

// validSpan 核对月内有限半开交集及每条真实依据的企业、段和批准区间。
func (e *payrollExportSlice) validSpan(month orgfacts.Period) bool {
	s := e.segment
	if !payrollExportDays(e.part) || !payrollCovers(month, e.part) || !payrollCovers(payrollLife(s), e.part) {
		return false
	}
	for _, basis := range e.basis {
		// 依据必须属于同一真实段并完整覆盖本片，缺失或替代版本均拒绝。
		if basis == nil || basis.ID <= 0 || basis.TenantID != s.TenantID || basis.SegmentID != s.ID ||
			basis.ReplacedBy != nil || !payrollCovers(payrollLife(basis), e.part) {
			return false
		}
	}
	return slices.Equal(e.basisIDs, payrollExportBasisIDs(e.basis))
}

// payrollExportBasisIDs 从真实依据提取正整数编号并排序去重。
func payrollExportBasisIDs(rows []*ent.HcmPerBasis) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			ids = append(ids, row.ID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// payrollExportSource 生成包含真实修订编号和版本的受控来源引用。
func payrollExportSource(revision *ent.HcmRevision) string {
	if revision == nil {
		return ""
	}
	return fmt.Sprintf("revision:%d:%d", revision.ID, revision.Version)
}

// payrollExportDays 只接受有限、合法且非空的半开业务日期区间。
func payrollExportDays(part orgfacts.Period) bool {
	from, err := time.Parse(time.DateOnly, part.From)
	if err != nil {
		return false
	}
	until, err := time.Parse(time.DateOnly, part.Until)
	return err == nil && from.Before(until)
}

// payrollExportRef 严格匹配数据库受控引用的一百二十八字节及字符边界。
func payrollExportRef(raw string) bool {
	if len(raw) == 0 || len(raw) > 128 || !payrollExportAlnum(raw[0]) {
		return false
	}
	for i := 1; i < len(raw); i++ {
		c := raw[i]
		if !payrollExportAlnum(c) && c != '_' && c != '.' && c != ':' && c != '-' {
			return false
		}
	}
	return true
}

// payrollExportAlnum 限定受控引用使用 ASCII 字母和数字。
func payrollExportAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// payrollExportDigest 只接受六十四位小写 SHA-256 十六进制摘要。
func payrollExportDigest(raw string) bool {
	if len(raw) != 64 {
		return false
	}
	for i := range len(raw) {
		c := raw[i]
		if c < '0' || c > '9' && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
