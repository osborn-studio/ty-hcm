// 核验工作台的资料与原件定位只从本次授权的修订提取，不签发原件展示凭据。
package data

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ApprovalFiles 在已持锁的审批任务上核全套证件、授权来源、池行和最早期限。
func (r ViewRepo) ApprovalFiles(ctx context.Context, tx *ent.Tx, route per.ViewRoute) ([]per.Original, error) {
	if route.Purpose != "APPROVAL" {
		return nil, roles.ErrForbidden
	}
	f, err := r.current(ctx, tx, per.ViewRequest{Route: route})
	if err != nil {
		return nil, roles.ErrForbidden
	}
	return f.set.Files, nil
}

// ReviewFiles 核验用单独材料必须是本版在用原件。整件沿用各自顺序。
func ReviewFiles(d *ent.HcmPerDocket) []per.Original {
	var files []per.Original
	for _, key := range []string{"identity.photo", "bank.photo"} {
		if set, err := EntryPhotoSet(d, key); err == nil {
			files = append(files, set.Files...)
		}
	}
	for _, key := range []string{"registration", "materials"} {
		if f, ok := EntryFieldOriginal(d, key); ok {
			files = append(files, f)
		}
	}
	return files
}

// ReviewValues 对整卡或证件共用密文只投影实际获权的叶子，查阅留证失败不交付正文。
func (u EntryUnseal) ReviewValues(ctx context.Context, tx *ent.Tx, q EntryUnsealQuery, binding int64) (map[string]string, error) {
	if len(q.Allowed) == 0 {
		return nil, nil
	}
	values, err := u.CurrentValues(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	ids := q.reviewIDs(values)
	// 普通查阅只记授准，不写原件展示阶段。
	if err = q.logReview(ctx, tx, ids, reviewReader{int64(u.Store.Session.UserID), binding}); err != nil {
		return nil, err
	}
	return values, nil
}

// reviewIDs 移除配对密文中未获权的字段，同份密文只留一条查阅记录。
func (q EntryUnsealQuery) reviewIDs(values map[string]string) map[int64]string {
	ids := map[int64]string{}
	for key := range values {
		if !slices.Contains(q.Allowed, key) {
			delete(values, key)
			continue
		}
		v, item := q.Form.Content.Fields[key], selfItem(key)
		if v.Source == "SHARED" && key == "identity.kind" {
			item = "ID"
		}
		ids[v.Ref] = item
	}
	return ids
}

// reviewReader 来自当前账套和登录绑定，不能由页面指定。
type reviewReader struct {
	user    int64 // 当前账号
	binding int64 // 实际办理绑定
}

// logReview 批量记录本次实际解封的密文和办理稿版本，不写入业务值。
func (q EntryUnsealQuery) logReview(ctx context.Context, tx *ent.Tx, ids map[int64]string, a reviewReader) error {
	if len(ids) == 0 {
		return nil
	}
	d := q.Docket
	rows := make([]*ent.HcmPerViewLogCreate, 0, len(ids))
	for id, item := range ids {
		if id <= 0 || item == "" || a.binding <= 0 || a.user <= 0 {
			return roles.ErrConflict
		}
		// 用本单版本、经办代次和实际读者绑定定位这次查阅。
		scope := sumText([]byte(fmt.Sprintf("entry-review/%d/%d/%d/%d/%d", d.RevisionID, d.Version, d.OwnerEpoch, a.binding, id)))
		row := tx.HcmPerViewLog.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).
			SetUserID(a.user).SetBindingID(a.binding).SetPurpose("DETAIL").SetFieldCode(item).SetSecretID(id).
			SetTraceKey(perlog.Trace(ctx)).SetScopeDigest(scope).SetReadKey(rand.Text()).SetPhase("GRANTED")
		rows = append(rows, row)
	}
	return tx.HcmPerViewLog.CreateBulk(rows...).Exec(ctx)
}

// CurrentOriginals 取当前槽位清单，顺序不受存储映射遍历顺序影响。
func (c FormContent) CurrentOriginals() []per.Original {
	out := slices.Clone(c.Originals.Files)
	if c.Card.ID > 0 {
		if set, err := c.cardSet(); err == nil {
			out = append(out, set.Files...)
		}
	}
	for _, category := range []string{per.CategoryEntryForm, per.CategoryOther} {
		if f := c.Pictures[category+"/1"]; f.ID > 0 && c.currentMaterial(f) {
			out = append(out, f)
		}
	}
	return out
}
