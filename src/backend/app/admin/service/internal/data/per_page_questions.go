// 将获权的退回说明合并到原有列表密文批次，不逐行读取。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/per"
	"maps"
	"slices"
)

// questionRefs 退回项必须同时在当版表单、资料权限和实际核验命令内。
func (p *PageRead) questionRefs() []int64 {
	if p.Doc.Stage == "FILL" {
		for _, k := range []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number", "identity.photo", "bank.photo"} {
			if p.Visible[k] && p.form.Fields[k].Ref == 0 {
				p.Missing = append(p.Missing, k)
			}
		}
	}
	// 只关联本次退回点名且有权查看的项目。
	var ids []int64
	for key, v := range p.form.Returns {
		if !p.Visible[key] {
			continue
		}
		p.Missing = append(p.Missing, key)
		for _, id := range append([]int64{v.Reason}, v.More...) {
			if p.Commands[id] > 0 {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// notes 避免借用其他单据、其他版本或已清除的说明。
func (p *PageRead) notes(r SecretRepo, batch map[int64]unsealBatch) error {
	if len(p.Commands) == 0 {
		return nil
	}
	texts := map[int64]string{}
	for id, cmd := range p.Commands {
		b := batch[id]
		row := b.byID[id]
		if !livePageNote(row, cmd, b.uses) {
			continue
		}
		// 核实用途仍有效后才允许解封。
		v, err := (selfReasonRead{store: r}).reasonText(row)
		if err != nil {
			return err
		}
		texts[id] = v
	}
	p.Notes = (SelfEntry{Form: EntryForm{Content: p.form}}).groupReasons(texts)
	return nil
}

// livePageNote 沿用本人补交说明的命令和保留用途约束。
func livePageNote(row *ent.HcmPerSecret, cmd int64, uses []*ent.HcmPerRetention) bool {
	if row == nil || row.Item != "REASON" || row.CommandID == nil || *row.CommandID != cmd || row.ObjectKey != nil {
		return false
	}
	var live bool
	for _, u := range uses {
		if u.State == "OPEN" && u.ClosedAt == nil {
			live = usable(u)
		}
	}
	return live
}

// PagePhotoResults 同一批只读当前照片依据的结论，不取识别读数。
func PagePhotoResults(ctx context.Context, tx *ent.Tx, jobs []per.PhotoRequest) (map[string]per.PhotoResult, error) {
	out := map[string]per.PhotoResult{}
	if len(jobs) == 0 {
		return out, nil
	}
	var filters []predicate.HcmPerRecognition
	for _, j := range jobs {
		filters = append(filters, readingFilter(j))
	}
	rows, err := tx.HcmPerRecognition.Query().Where(m.Or(filters...)).Select(m.FieldBasisDigest, m.FieldVerdict, m.FieldResultSecretID).All(ctx)
	if err != nil {
		return nil, err
	}
	// 同一依据存在多个引擎结果时不采用不确定结论。
	for _, row := range rows {
		if row.ResultSecretID == nil || row.Verdict == nil || out[row.BasisDigest] != "" {
			out[row.BasisDigest] = per.NoReading
			continue
		}
		out[row.BasisDigest] = per.PhotoResult(*row.Verdict)
	}
	return out, nil
}

// pageNoteUses 补交说明按核验命令保留用途核对，单独于带归属的姓名和安排。
func (r SecretRepo) pageNoteUses(ctx context.Context, tx *ent.Tx, records []*ent.HcmPerSecret) (map[int64]unsealBatch, error) {
	regular, reasons := pageNoteGroups(records)
	return r.combineNotes(ctx, tx, regular, reasons)
}

// pageNoteGroups 照片与原因分开核对保留用途。
func pageNoteGroups(records []*ent.HcmPerSecret) ([]*ent.HcmPerSecret, map[int64]*ent.HcmPerSecret) {
	var regular []*ent.HcmPerSecret
	reasons := map[int64]*ent.HcmPerSecret{}
	for _, row := range records {
		if row.Item == "REASON" {
			reasons[row.ID] = row
		} else {
			regular = append(regular, row)
		}
	}
	return regular, reasons
}

// combineNotes 无普通资料时不启动原件用途核查。
func (r SecretRepo) combineNotes(ctx context.Context, tx *ent.Tx, regular []*ent.HcmPerSecret, reasons map[int64]*ent.HcmPerSecret) (map[int64]unsealBatch, error) {
	batch := map[int64]unsealBatch{}
	var err error
	if len(regular) > 0 {
		batch, err = r.pageUses(ctx, tx, regular)
	}
	if err != nil || len(reasons) == 0 {
		return batch, err
	}
	uses, err := tx.HcmPerRetention.Query().Where(u.TenantID(int64(r.Session.TenantID)), u.SecretIDIn(slices.Collect(maps.Keys(reasons))...), u.State("OPEN"), u.ClosedAtIsNil()).Order(ent.Asc(u.FieldID)).All(ctx)
	for _, v := range uses {
		batch[v.SecretID] = unsealBatch{byID: reasons, uses: []*ent.HcmPerRetention{v}}
	}
	return batch, err
}
