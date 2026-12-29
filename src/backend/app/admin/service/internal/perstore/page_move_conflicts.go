// 经办预览只提取实际冲突的原单，业务判定仍走送审时的同一冲突矩阵。
package perstore

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// MoveConflicts 只返回本账套的原单供调用方再次验权，不能直接对外返回。
func MoveConflicts(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, rev *ent.HcmRevision) ([]*ent.HcmPerDocket, error) {
	m, err := readMatter(d, rev)
	if err != nil {
		return nil, err
	}
	if err = actionStage(&m, "SUBMIT"); err != nil {
		return nil, err
	}
	x := matterScope{owner: d, next: m, pageDocs: map[int]*ent.HcmPerDocket{}}
	if _, err = x.load(ctx, tx); err != nil {
		return nil, err
	}
	return x.pageConflicts()
}

// pageConflicts 同一工作可能有多张冲突单。每次仅判断一张，避免不可见单据遮挡可见单据。
func (x *matterScope) pageConflicts() ([]*ent.HcmPerDocket, error) {
	var docs []*ent.HcmPerDocket
	for index, row := range x.pageDocs {
		_, err := per.CheckMatters(x.next, x.rows[index:index+1])
		if errors.Is(err, orgfacts.ErrConflict) {
			docs = append(docs, row)
		} else if err != nil {
			return nil, err
		}
	}
	return docs, nil
}
