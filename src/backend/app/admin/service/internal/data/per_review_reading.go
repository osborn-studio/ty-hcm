// 经办在原单锁内核对当前照片和字段依据对应的最终读数。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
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
