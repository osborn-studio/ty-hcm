// 员工详情用本次日名册定位，沿用原件查看、完整返回与展示回执。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dailyMaterial 日行、原单及件版联合约束。
func (s *Platform) dailyMaterial(ctx context.Context, q *api.EntryMaterialViewRequest) (*api.EntryMaterialBody, error) {
	return rosterCall(ctx, s, q, func(a directory.SelfAccess) (*api.EntryMaterialBody, error) {
		m, err := parseMaterialTarget(q.CaseId, q.AssetId, q.Edition)
		if err != nil {
			return nil, err
		}
		store, req, err := a.DailyPicture(ctx, q.Daily, s.dailyVault(a), m.request(per.ViewRoute{Case: m.Case}))
		if err != nil {
			return nil, err
		}
		return receive((ViewService{Store: store}).Receive(ctx, req))
	})
}

// dailyShown 展示后重验原工作、用途及传输键。
func (s *Platform) dailyShown(ctx context.Context, q *api.EntryMaterialViewAck) (*api.Empty, error) {
	return rosterCall(ctx, s, q, func(a directory.SelfAccess) (*api.Empty, error) {
		m, err := parseMaterialTarget(q.CaseId, q.AssetId, q.Edition)
		if err != nil || !viewKey(q.ReadKey) {
			return nil, roles.ErrInvalid
		}
		store, req, err := a.DailyPicture(ctx, q.Daily, s.dailyVault(a), m.request(per.ViewRoute{Case: m.Case}))
		if err != nil {
			return nil, err
		}
		if err = (ViewService{Store: store}).Displayed(ctx, per.ViewTicket{Request: req, ReadKey: q.ReadKey}); err != nil {
			return nil, err
		}
		return &api.Empty{}, nil
	})
}
