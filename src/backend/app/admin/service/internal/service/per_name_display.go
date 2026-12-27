// 同名核查复用申请人的当前登录和原件传输服务，展示回执只用于本代核查。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// NameDisplay 服务内按锁定的核查来源组装，不开放任意资产的下载。
type NameDisplay struct {
	Access directory.NameOriginals // 当前核查办理人与被核档案
}

// PersonnelNameDisplay 与审批使用同一个已选账的资料仓储，核查资格按候选单独重建。
func (s *Platform) PersonnelNameDisplay(ctx context.Context, q directory.NameReview) (NameDisplay, error) {
	w, err := s.workflow(ctx, "PER")
	if err != nil {
		return NameDisplay{}, errView
	}
	a, ok := w.ApprovalViews.(directory.OriginalAccess)
	if !ok || a.Store.Keys == nil {
		return NameDisplay{}, errView
	}
	return NameDisplay{Access: a.NameViews(q)}, nil
}

// Download 使用 0021 已有的逐块核权、截止和传输失败留痕。
func (s NameDisplay) Download(ctx context.Context, q per.ViewRequest, send ViewWriter) (string, error) {
	v := ViewService{Store: s.Access.Repo()}
	return v.Download(ctx, q, send)
}

// Displayed 同名专用展示不能复用同意、普通查阅或现场核验的键。
func (s NameDisplay) Displayed(ctx context.Context, t per.ViewTicket) error {
	_, err := personnelAction(ctx, func(ctx context.Context) (bool, error) {
		if t.ReadKey == "" || !t.Request.Valid() || t.Request.Route.Purpose != "NAME" {
			return false, errView
		}
		if e := s.Access.Repo().NameShown(ctx, t); e != nil {
			return false, errView
		}
		return true, nil
	})
	return err
}
