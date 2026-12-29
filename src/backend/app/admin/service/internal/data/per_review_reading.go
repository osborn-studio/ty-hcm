// 经办在原单锁内核对当前照片和字段依据对应的最终读数。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/per"
)

// EntryPhotoResult 与识别领取的去重条件共用同一个已完成结果，停用引擎不掩盖已知异常。
func EntryPhotoResult(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (per.PhotoResult, error) {
	if tx == nil || !j.Valid() {
		return "", errSecret
	}
	current := recognitionTx{Tx: tx, RecognitionTarget: RecognitionTarget{Job: j}}
	row, err := current.reading().Only(ctx)
	if ent.IsNotFound(err) {
		return per.NoReading, nil
	}
	// 已完成却缺少凭据的记录不能按无读数放行。
	if err != nil || row.Verdict == nil || row.ResultSecretID == nil {
		return "", errSecret
	}
	return per.PhotoResult(*row.Verdict), nil
}

// EntryPhotoResults 一次读取经核准的当前照片项。无读数保留人工提示，重复或残缺结论拒绝展示。
func EntryPhotoResults(ctx context.Context, tx *ent.Tx, jobs []per.PhotoRequest) (map[per.PhotoField]per.PhotoResult, error) {
	out, _, err := currentReadings(ctx, tx, jobs)
	return out, err
}

// currentReadings 提示与原文共用同一批核验依据，返回解封所需的最少定位列。
func currentReadings(ctx context.Context, tx *ent.Tx, jobs []per.PhotoRequest) (map[per.PhotoField]per.PhotoResult, []*ent.HcmPerRecognition, error) {
	out := make(map[per.PhotoField]per.PhotoResult)
	if len(jobs) == 0 {
		return out, nil, nil
	}
	// 与单项决定共用企业、原件、字段、依据和完成状态，不读取密文。
	var filters []predicate.HcmPerRecognition
	for _, j := range jobs {
		out[j.Field] = per.NoReading
		filters = append(filters, readingFilter(j))
	}
	rows, err := tx.HcmPerRecognition.Query().Where(m.Or(filters...)).Select(m.FieldAssetID, m.FieldFieldCode, m.FieldVerdict, m.FieldResultSecretID).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	results, err := collectReadings(rows, out)
	return results, rows, err
}

// collectReadings 只有带结果凭据的唯一终态可作为当前项提示。
func collectReadings(rows []*ent.HcmPerRecognition, out map[per.PhotoField]per.PhotoResult) (map[per.PhotoField]per.PhotoResult, error) {
	seen := map[per.PhotoField]bool{}
	for _, row := range rows {
		field := per.PhotoField(row.FieldCode)
		if seen[field] || row.Verdict == nil || row.ResultSecretID == nil {
			return nil, errSecret
		}
		seen[field] = true
		out[field] = per.PhotoResult(*row.Verdict)
	}
	return out, nil
}

// readingFilter 按逐项依据跨引擎查已完成读数。
func readingFilter(j per.PhotoRequest) predicate.HcmPerRecognition {
	return m.And(m.TenantID(j.Tenant), m.AssetID(j.Asset), m.FieldCode(string(j.Field)), m.BasisDigest(j.Basis), m.State("DONE"))
}
