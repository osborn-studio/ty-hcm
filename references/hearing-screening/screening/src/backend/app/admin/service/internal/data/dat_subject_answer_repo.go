package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/subjectanswer"
)

// SubjectAnswerRepo 受试者答卷仓储(CQUE-06/08)。终态表:仅 Create + 读,无 Update。
type SubjectAnswerRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewSubjectAnswerRepo 构造受试者答卷仓储。
func NewSubjectAnswerRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *SubjectAnswerRepo {
	return &SubjectAnswerRepo{
		log:       ctx.NewLoggerHelper("dat/subject-answer/repo/mobile-service"),
		entClient: entClient,
	}
}

// GetBySubjectAndQuestionnaire 按受试者+问卷取答卷(重复答卷拦截 + 结果查询)。
// 未命中返回 (nil,nil)。
func (r *SubjectAnswerRepo) GetBySubjectAndQuestionnaire(ctx context.Context, subjectID, questionnaireID uint32) (*ent.SubjectAnswer, error) {
	// (subject_id,questionnaire_id) 唯一,Only 安全
	entity, err := r.entClient.Client().SubjectAnswer.Query().
		Where(
			subjectanswer.SubjectIDEQ(subjectID),
			subjectanswer.QuestionnaireIDEQ(questionnaireID),
		).
		Only(ctx)
	if err != nil {
		// 无答卷(重复校验/结果查询的正常态)
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("query subject answer failed: %s", err.Error())
		return nil, mobileV1.ErrorInternalServerError("query data failed")
	}
	return entity, nil
}

// Client 暴露 ent client(供 service 跨表事务 data.WithTx 使用)。
func (r *SubjectAnswerRepo) Client() *entCrud.EntClient[*ent.Client] {
	return r.entClient
}

// MapBySubjectIDs 批量预载多受试记录的答卷(DAT 列表问卷列/导出组装,禁 N+1;计划 220945 附加读方法)。
func (r *SubjectAnswerRepo) MapBySubjectIDs(ctx context.Context, subjectIDs []uint32) (map[uint32]*ent.SubjectAnswer, error) {
	// 空入参防全表
	if len(subjectIDs) == 0 {
		return map[uint32]*ent.SubjectAnswer{}, nil
	}
	rows, err := r.entClient.Client().SubjectAnswer.Query().
		Where(subjectanswer.SubjectIDIn(subjectIDs...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("map subject answers failed: %s", err.Error())
		return nil, mobileV1.ErrorInternalServerError("query answers failed")
	}
	// 一受试者一答卷(唯一索引),直接按 subject 索引
	out := make(map[uint32]*ent.SubjectAnswer, len(rows))
	for _, row := range rows {
		out[row.SubjectID] = row
	}
	return out, nil
}

// buildAnswerCreate 组装终态答卷 Create builder(client 与 tx 两路共用,防复制)。
// 显式填时间戳:mixin.TimeAt 无 Default/Hook 且 DB 无默认值,不设则 created_at/updated_at 落 NULL
// (GetResult/SubmitAnswers 的 toSurveyResult 会 nil panic)。
func buildAnswerCreate(c *ent.SubjectAnswerClient, a *ent.SubjectAnswer) *ent.SubjectAnswerCreate {
	now := time.Now()
	// 终态 INSERT once:全字段写入,tenant_id 由 service SetTenantID
	return c.Create().
		SetSubjectID(a.SubjectID).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetNillableActivityID(a.ActivityID).
		SetNillableActivityCode(a.ActivityCode).
		SetQuestionnaireID(a.QuestionnaireID).
		SetNillableTenantID(a.TenantID).
		SetStructVersion(a.StructVersion).
		SetNillableAnswersPayload(a.AnswersPayload).
		SetNillableScoringRulesSnapshot(a.ScoringRulesSnapshot).
		SetTotalScore(a.TotalScore).
		SetNillableLevelCode(a.LevelCode).
		SetNillableLevelName(a.LevelName).
		SetNillableAdvice(a.Advice).
		SetNillableNextRoute(a.NextRoute).
		SetNillableClientRequestID(a.ClientRequestID)
}

// Create 落库终态答卷(tenant_id 由 service 显式写入;失败返 raw err 供 catch 唯一冲突)。
func (r *SubjectAnswerRepo) Create(ctx context.Context, a *ent.SubjectAnswer) (*ent.SubjectAnswer, error) {
	created, err := buildAnswerCreate(r.entClient.Client().SubjectAnswer, a).Save(ctx)
	if err != nil {
		// (subject_id,questionnaire_id) 唯一冲突交调用方 catch
		r.log.Errorf("create subject answer failed: %s", err.Error())
		return nil, err
	}
	return created, nil
}

// CreateInTx 事务内落库终态答卷(答卷+状态埋点同事务,SR-2;失败返 raw err 供 catch 唯一冲突)。
func (r *SubjectAnswerRepo) CreateInTx(ctx context.Context, tx *ent.Tx, a *ent.SubjectAnswer) (*ent.SubjectAnswer, error) {
	created, err := buildAnswerCreate(tx.SubjectAnswer, a).Save(ctx)
	if err != nil {
		// 唯一冲突交调用方 catch(随事务回滚)
		r.log.Errorf("create subject answer in tx failed: %s", err.Error())
		return nil, err
	}
	return created, nil
}
