package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	entCrud "github.com/tx7do/go-crud/entgo"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actquestionnairesnapshot"
	"go-wind-admin/app/admin/service/internal/data/ent/acttestcombosnapshot"
)

// ActSnapshotRepo 活动快照读取仓库（写入由 ActivityRepo.Publish 事务内完成；本仓库供 ViewSnapshot 读取）
type ActSnapshotRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewActSnapshotRepo 创建快照读取仓库
func NewActSnapshotRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ActSnapshotRepo {
	return &ActSnapshotRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/act-snapshot"),
	}
}

// Get 按活动 ID + 类型读取快照（ViewSnapshot，ACT-R18；未发布无快照返 NotFound）
func (r *ActSnapshotRepo) Get(ctx context.Context, activityId uint32, snapshotType actV1.ActivitySnapshot_SnapshotType) (*actV1.ActivitySnapshot, error) {
	switch snapshotType {
	case actV1.ActivitySnapshot_QUESTIONNAIRE:
		row, err := r.entClient.Client().ActQuestionnaireSnapshot.Query().
			Where(actquestionnairesnapshot.ActivityIDEQ(activityId)).Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, adminV1.ErrorNotFound("活动未发布，无问卷快照")
			}
			r.log.Errorf("读取问卷快照失败 activity=%d: %s", activityId, err.Error())
			return nil, adminV1.ErrorInternalServerError("query questionnaire snapshot failed")
		}
		return toSnapshotDTO(row.ActivityID, actV1.ActivitySnapshot_QUESTIONNAIRE, row.SourceID, row.SourceStructVersion, derefString(row.Content), row.SnapshotAt, row.SnapshotBy), nil

	case actV1.ActivitySnapshot_TEST_COMBO:
		row, err := r.entClient.Client().ActTestComboSnapshot.Query().
			Where(acttestcombosnapshot.ActivityIDEQ(activityId)).Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, adminV1.ErrorNotFound("活动未发布，无组合快照")
			}
			r.log.Errorf("读取组合快照失败 activity=%d: %s", activityId, err.Error())
			return nil, adminV1.ErrorInternalServerError("query test combo snapshot failed")
		}
		return toSnapshotDTO(row.ActivityID, actV1.ActivitySnapshot_TEST_COMBO, row.SourceID, row.SourceStructVersion, derefString(row.Content), row.SnapshotAt, row.SnapshotBy), nil

	default:
		return nil, adminV1.ErrorBadRequest("无效的快照类型")
	}
}

// toSnapshotDTO 组装快照 DTO（时间转 Timestamp）
func toSnapshotDTO(activityId uint32, t actV1.ActivitySnapshot_SnapshotType, sourceID, sourceVer uint32, content string, at *time.Time, by *uint32) *actV1.ActivitySnapshot {
	dto := &actV1.ActivitySnapshot{
		ActivityId:          &activityId,
		Type:                &t,
		SourceId:            &sourceID,
		SourceStructVersion: &sourceVer,
		Content:             &content,
	}
	if by != nil {
		dto.SnapshotBy = by
	}
	if at != nil {
		dto.SnapshotAt = timestamppb.New(*at)
	}
	return dto
}
