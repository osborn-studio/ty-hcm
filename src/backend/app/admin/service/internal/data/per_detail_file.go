// 原单受控下载按冻结原件逐件查阅，沿用 0021 每次授准、续传和结束时的锁及资格判定。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// DetailFile 将已获权的单张原件与业务层锁内重新取得的本修订材料对齐，不得覆盖授权回调。
func DetailFile(source ViewRepo, q per.ViewRequest, file per.Original) (ViewRepo, error) {
	r, a := q.Route, source.Store.Session
	if !q.Valid() || r.Purpose != "DETAIL" || source.Revision == nil || source.Authorize == nil || q.Asset != file.ID || q.Edition != file.Edition {
		return ViewRepo{}, errSecret
	}
	if r.Tenant != int64(a.TenantID) || r.Book != a.BookID || r.User != int64(a.UserID) {
		return ViewRepo{}, errSecret
	}
	// 只改变返回的集合，保持真实资料库、用途守卫和实时授权。
	repo := source
	repo.Revision = func(ctx context.Context, tx *ent.Tx, current per.ViewRequest) (per.OriginalSet, error) {
		if current != q {
			return per.OriginalSet{}, errSecret
		}
		set, err := source.Revision(ctx, tx, current)
		if err != nil {
			return per.OriginalSet{}, errSecret
		}
		return detailFileSet(set, file)
	}
	return repo, nil
}

// detailFileSet 密文轮换只改变存储行版本，业务用途、稳定号或版次改变均须重新打开原单。
func detailFileSet(set per.OriginalSet, file per.Original) (per.OriginalSet, error) {
	found := false
	for _, piece := range set.Files {
		if piece.ID != file.ID {
			continue
		}
		if found || piece != file {
			return per.OriginalSet{}, errSecret
		}
		found = true
	}
	// 查阅一张只向授权方交本件，不能为同一修订的其他槽位背书。
	set.Files = []per.Original{file}
	if !found || !set.Valid("DETAIL") {
		return per.OriginalSet{}, errSecret
	}
	return set, nil
}
