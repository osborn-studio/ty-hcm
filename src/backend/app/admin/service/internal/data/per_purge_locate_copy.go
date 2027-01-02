// 同一人的其他密文、上传分块、批次文件和旧附件。有自己期限的各自清除，没有期限的不放行。
package data

import (
	"context"

	"entgo.io/ent/dialect/sql"

	f "go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	am "go-wind-admin/app/admin/service/internal/data/ent/hcmperarchivemap"
	af "go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	gr "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	il "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	pt "go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	rc "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// related 指定类别的其他密文。没清除又没有期限的，无法保证以后会清除。
func (v *locateScope) related(match func(string) bool) (string, error) {
	result := locateAbsent
	for _, row := range v.kin {
		if !match(row.Item) {
			continue
		}
		// 已清除的只证明有过，不影响其他件的结论。
		if row.EraseState == "PURGED" {
			if result == locateAbsent {
				result = locateCleared
			}
			continue
		}
		if !v.dated[row.ID] {
			return "", ErrPurgePending
		}
		result = locateIndependent
	}
	return result, nil
}

// readings 识别结果，以及以本件照片为来源的识别任务。
func (v *locateScope) readings(ctx context.Context) (string, error) {
	if v.row.Item == "ASSET" {
		if err := v.recognitions(ctx); err != nil {
			return "", err
		}
	}
	return v.related(func(item string) bool { return item == "READING" })
}

// recognitions 正在识别时照片仍在使用，识别结果必须在已找到的密文里。
func (v *locateScope) recognitions(ctx context.Context) error {
	file, err := v.tx.HcmPerAsset.Query().Where(a.TenantID(v.tenant), a.SecretID(v.row.ID)).Only(ctx)
	if err != nil {
		return err
	}
	rows, err := v.tx.HcmPerRecognition.Query().Where(rc.TenantID(v.tenant), rc.AssetID(file.ID)).All(ctx)
	if err != nil {
		return err
	}
	// 识别结果另存为一份密文，须在关联范围内找得到。
	known := map[int64]bool{}
	for _, row := range v.kin {
		known[row.ID] = true
	}
	for _, row := range rows {
		if row.State == "PROCESSING" || row.ResultSecretID != nil && !known[*row.ResultSecretID] {
			return ErrPurgePending
		}
	}
	return nil
}

// uploads 本件、本批或同一指令的上传分块都清掉后才放行。
func (v *locateScope) uploads(ctx context.Context) (string, error) {
	ids, err := v.tx.HcmPerUpload.Query().Where(up.TenantID(v.tenant), func(q *sql.Selector) { q.Where(v.uploadMatch(q)) }).IDs(ctx)
	if err != nil {
		return "", err
	}
	parts, err := v.tx.HcmPerPart.Query().Where(pt.TenantID(v.tenant), pt.UploadIDIn(ids...)).Select(pt.FieldState).All(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range parts {
		if row.State != "PURGED" {
			return "", ErrPurgePending
		}
	}
	// 启用名单原件也是暂存，按自己的期限清除。
	result, err := v.related(func(item string) bool { return item == "TEMP" })
	if err == nil && result == locateAbsent && len(parts) > 0 {
		result = locateCleared
	}
	return result, err
}

// uploadMatch 上传记录可能挂在原件、批次或受理指令上。
func (v *locateScope) uploadMatch(q *sql.Selector) *sql.Predicate {
	file := sql.Table(a.Table)
	own := sql.Select(file.C(a.FieldID)).From(file).Where(sql.And(sql.EQ(file.C(a.FieldTenantID), v.tenant), sql.EQ(file.C(a.FieldSecretID), v.row.ID)))
	list := []*sql.Predicate{sql.In(q.C(up.FieldAssetID), own)}
	if v.row.CommandID != nil {
		list = append(list, sql.EQ(q.C(up.FieldCommandID), *v.row.CommandID))
	}
	if len(v.batches) > 0 {
		list = append(list, sql.In(q.C(up.FieldBatchID), anyValues(v.batches)...))
	}
	return sql.Or(list...)
}

// anyValues 转为查询参数。
func anyValues(list []int64) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = v
	}
	return out
}

// transfers 本人原单来自的导入批次，其文件必须已清理。
func (v *locateScope) transfers(ctx context.Context) (string, error) {
	batches, err := v.importBatches(ctx)
	if err != nil {
		return "", err
	}
	files, err := v.tx.HcmPerArtifact.Query().Where(af.TenantID(v.tenant), af.BatchIDIn(batches...)).Select(af.FieldState).All(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range files {
		if row.State != "CLEANED" {
			return "", ErrPurgePending
		}
	}
	// 问题报告有自己的期限。
	result, err := v.related(func(item string) bool { return item == "REPORT" })
	if err == nil && result == locateAbsent && len(files) > 0 {
		result = locateCleared
	}
	return result, err
}

// importBatches 从提交组和逐人导入行找到全部批次。
func (v *locateScope) importBatches(ctx context.Context) ([]int64, error) {
	out := append([]int64(nil), v.batches...)
	groups, err := v.tx.HcmPerGroup.Query().Where(gr.TenantID(v.tenant), gr.CaseIDIn(v.cases...)).Select(gr.FieldBatchID).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range groups {
		out = appendValue(out, &row.BatchID)
	}
	// 逐人导入行可能早于原单，按人员键再找一遍。
	rows, err := v.tx.HcmPerImportLine.Query().Where(il.TenantID(v.tenant), il.Or(il.CaseIDIn(v.cases...), il.SubjectKeyIn(v.subjects...))).
		Select(il.FieldBatchID).All(ctx)
	for _, row := range rows {
		out = appendValue(out, &row.BatchID)
	}
	return out, err
}

// attachments 旧入口的明文附件要先迁出，其他原件各有期限。
func (v *locateScope) attachments(ctx context.Context) (string, error) {
	bound, err := v.tx.HcmPerAsset.Query().Where(a.TenantID(v.tenant), a.SecretID(v.row.ID), a.Or(a.FileRefIDNotNil(), a.ArtifactIDNotNil())).Exist(ctx)
	if err != nil || bound {
		return "", ErrPurgePending
	}
	revisions, err := v.tx.HcmRevision.Query().Where(r.TenantID(v.tenant), r.Or(r.CaseIDIn(v.cases...), r.SubjectKeyIn(v.subjects...))).IDs(ctx)
	if err != nil {
		return "", err
	}
	// 旧附件是明文，只要还挂着就不放行。
	open, err := v.tx.HcmFileRef.Query().Where(f.TenantID(v.tenant), f.RevisionIDIn(revisions...), f.SlotKeyHasPrefix("PER_"), f.RemovedAtIsNil(), notMoved).Exist(ctx)
	if err != nil || open {
		return "", ErrPurgePending
	}
	return v.related(func(item string) bool { return item == "ASSET" })
}

// notMoved 已迁成受控密文的旧附件由迁出件负责。
func notMoved(q *sql.Selector) {
	m := sql.Table(am.Table)
	moved := sql.Select(m.C(am.FieldID)).From(m).Where(sql.And(
		sql.ColumnsEQ(m.C(am.FieldTenantID), q.C(f.FieldTenantID)), sql.ColumnsEQ(m.C(am.FieldRowID), q.C(f.FieldID)),
		sql.EQ(m.C(am.FieldObjectKind), "FILE"), sql.EQ(m.C(am.FieldState), "MOVED")))
	q.Where(sql.NotExists(moved))
}

// notes 受控说明和任职备注。
func (v *locateScope) notes(context.Context) (string, error) {
	return v.related(func(item string) bool { return item == "REASON" || item == "NOTE" })
}

// copies 其他单据里的同类资料，以及结构化资料。
func (v *locateScope) copies(context.Context) (string, error) {
	return v.related(func(item string) bool {
		switch item {
		case "READING", "TEMP", "REPORT", "ASSET", "REASON", "NOTE":
			return false
		}
		return true
	})
}
