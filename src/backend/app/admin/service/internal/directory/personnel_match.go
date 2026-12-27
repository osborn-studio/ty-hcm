// 人员查重必须先验证门店，来源内容不能绕过本次个人范围。
package directory

import (
	"context"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MatchPersonnel 只消费本次完整授权行对应的业务门店。
func (s SelfAccess) MatchPersonnel(ctx context.Context, in *api.PersonnelMatchRequest) (*api.PersonnelMatchReply, error) {
	version, err := per.RecordID(in.GetSourceVersion())
	// 不接受前导零版本或非标准化来源键。
	if err != nil || in.SourceVersion[0] == '0' || !matchKey(in.SourceKey) || !matchKey(in.ObjectId) {
		return nil, roles.ErrInvalid
	}
	return readPersonnel(ctx, s, func(ctx context.Context, r personnelRead) (*api.PersonnelMatchReply, error) {
		action := "match"
		if in.TraceId != "" {
			action = "pending"
		}
		// 跟踪号不能代替当前的门店授权。
		store, ok := r.matchStore(in.ObjectId, action)
		if !ok {
			return nil, roles.ErrForbidden
		}
		return r.matchSource(ctx, store, in, version)
	})
}

// matchKey 确保输入不会发生静默截断或改写。
func matchKey(raw string) bool {
	key, err := per.BusinessKey(raw)
	return err == nil && key == raw
}

// matchStore 从同一份完整许可取业务键，禁止把目录对象编号直接当作门店键。
func (r personnelRead) matchStore(id, action string) (string, bool) {
	items := personnelItems(r.cat)
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		// 目录项、授权及拒绝均按同一对象验证。
		if !ok || it.Action != action || row.Kind != "STORE" || row.ObjectID != id || r.proof.Denied(r.cat, it.ID, id) {
			continue
		}
		if personnelAllowed(r.q, it, row) {
			return row.Key, true
		}
	}
	return "", false
}

// matchSource 缺少核准来源时禁止给出未命中结论。
func (r personnelRead) matchSource(ctx context.Context, store string, in *api.PersonnelMatchRequest, version int64) (*api.PersonnelMatchReply, error) {
	day, err := time.Parse(time.DateOnly, r.q.Date)
	if err != nil {
		return nil, err
	}
	q := perstore.Lookup{Tenant: r.q.Tenant, Book: r.q.Book, Day: day, Store: store, Key: in.SourceKey, Version: version, Trace: in.TraceId}
	return q.Preview(ctx, r.db)
}

// matchStoreKey 直接发起没有来源对象，只能按已授权门店键匹配同一证明。
func (r personnelRead) matchStoreKey(key, action string) bool {
	items := personnelItems(r.cat)
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		// 目录项、对象和拒绝必须同时成立。
		if !ok || it.Action != action || row.Kind != "STORE" || row.Key != key || r.proof.Denied(r.cat, it.ID, row.ObjectID) {
			continue
		}
		if personnelAllowed(r.q, it, row) {
			return true
		}
	}
	return false
}
