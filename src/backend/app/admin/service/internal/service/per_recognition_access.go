// 本机识别取得当前选账与业务办理依据。未接资料或计期时不开放领取。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
)

// PersonnelRecognitionRepo 供受控本机服务使用，未注册对外读取器。
func (s *Platform) PersonnelRecognitionRepo(ctx context.Context, engine string) (data.RecognitionRepo, error) {
	w, err := s.workflow(ctx, "PER")
	if err != nil {
		return data.RecognitionRepo{}, errRecognition
	}
	a, ok := w.ApprovalViews.(directory.OriginalAccess)
	if !ok || !recognitionMaterialsReady(a.Store) || a.Store.EntryMaterials(int64(w.Editor.Actor.TenantID), "ASSET", "REASON") != nil {
		return data.RecognitionRepo{}, personnelFailure(errRecognition)
	}
	return a.Recognition(engine), nil
}

// PersonnelRecognition 只接受进程内配置版本和本机读取器。
func (s *Platform) PersonnelRecognition(ctx context.Context, cfg LocalRecognition) (*RecognitionService, error) {
	repo, err := s.PersonnelRecognitionRepo(ctx, cfg.version())
	if err != nil {
		return nil, err
	}
	return NewRecognitionService(repo, cfg), nil
}
