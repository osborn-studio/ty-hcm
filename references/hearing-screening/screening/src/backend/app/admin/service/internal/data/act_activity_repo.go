package data

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/go-utils/trans"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actactivity"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// ActivityListFilter 活动列表过滤条件（name 模糊、status 多选、场次时间区间，ACT-R61）
type ActivityListFilter struct {
	Keyword        string   // 活动名称模糊（通配符转义）
	Statuses       []string // 状态多选（DRAFT/PUBLISHED/...，空不过滤）
	StartDateFrom  *time.Time
	StartDateTo    *time.Time
}

// ActivityCreateParams 创建活动参数（code 由 service 层 Redis 取号生成后传入）
type ActivityCreateParams struct {
	Data       *actV1.Activity // 活动可写字段
	Code       string          // 活动编码（service 生成）
	OperatorId uint32          // 操作人
	TenantId   uint32          // 租户
}

// ActivityCreateResult 创建活动结果
type ActivityCreateResult struct {
	Id   uint32
	Code string
}

// ActivityUpdateParams 编辑活动参数（乐观锁 + 状态字段拦截由 service 做，repo 仅按 mask 落库）
type ActivityUpdateParams struct {
	Id         uint32
	Data       *actV1.Activity
	MaskPaths  []string // 归一化驼峰 mask（service 已白名单校验）
	Version    uint32
	OperatorId uint32
}

// SnapshotPayload 发布时深拷贝的快照内容（service 从 QUE/TST 读取构建后传入）
type SnapshotPayload struct {
	SourceID            uint32 // 来源问卷/组合 ID
	SourceStructVersion uint32 // 来源版本
	Content             string // 深拷贝 JSON 内容
}

// ActivityPublishParams 发布活动参数
type ActivityPublishParams struct {
	Id                 uint32
	Version            uint32
	OperatorId         uint32
	QrVerifyCode       string           // Q-A7 口径②下为空
	QrImageUrl         string           // 二维码成品图地址
	Questionnaire      *SnapshotPayload // 问卷快照
	TestCombo          *SnapshotPayload // 组合快照
}

// ActivityRepo 活动数据仓库（逻辑删除红线：查询经 aliveQuery 携带 deleted_token=0）
type ActivityRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper          *mapper.CopierMapper[actV1.Activity, ent.ActActivity]
	statusConverter *mapper.EnumTypeConverter[actV1.Activity_Status, actactivity.Status]
	repository      *entCrud.Repository[
		ent.ActActivityQuery, ent.ActActivitySelect,
		ent.ActActivityCreate, ent.ActActivityCreateBulk,
		ent.ActActivityUpdate, ent.ActActivityUpdateOne,
		ent.ActActivityDelete,
		predicate.ActActivity,
		actV1.Activity, ent.ActActivity,
	]
}

// NewActivityRepo 创建活动数据仓库（无 Redis——activityCode 取号在 service 层，repo 保持纯数据）
func NewActivityRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ActivityRepo {
	r := &ActivityRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/activity"),
		mapper:    mapper.NewCopierMapper[actV1.Activity, ent.ActActivity](),
		statusConverter: mapper.NewEnumTypeConverter[actV1.Activity_Status, actactivity.Status](
			actV1.Activity_Status_name, actV1.Activity_Status_value),
	}
	r.repository = entCrud.NewRepository[
		ent.ActActivityQuery, ent.ActActivitySelect,
		ent.ActActivityCreate, ent.ActActivityCreateBulk,
		ent.ActActivityUpdate, ent.ActActivityUpdateOne,
		ent.ActActivityDelete,
		predicate.ActActivity,
		actV1.Activity, ent.ActActivity,
	](r.mapper)
	// 时间转换器（必须）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 🔴 RR-MAP-01：status 枚举走 enumConverterPairs（禁裸 NewConverterPair）
	r.mapper.AppendConverters(enumConverterPairs(r.statusConverter))
	return r
}

// aliveQuery 存活过滤入口（deleted_token=0）——本仓库所有业务查询的统一入口
func (r *ActivityRepo) aliveQuery() *ent.ActActivityQuery {
	return r.entClient.Client().ActActivity.Query().Where(actactivity.DeletedTokenEQ(0))
}

// List 分页查询活动列表（仅存活；默认按创建时间倒序，ACT-R60）
func (r *ActivityRepo) List(ctx context.Context, req *paginationV1.PagingRequest, filter *ActivityListFilter) (*actV1.ListActivityResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.aliveQuery().Where(r.filterPredicates(filter)...)
	// 默认按创建时间倒序
	if len(req.GetOrderBy()) == 0 {
		builder = builder.Order(actactivity.ByCreatedAt(sql.OrderDesc()))
	}
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		r.log.Errorf("查询活动列表失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query activity list failed")
	}
	if ret == nil {
		return &actV1.ListActivityResponse{Total: 0, Items: nil}, nil
	}
	return &actV1.ListActivityResponse{Total: ret.Total, Items: ret.Items}, nil
}

// filterPredicates 组装列表过滤谓词：keyword 名称模糊、status 多选、场次区间
func (r *ActivityRepo) filterPredicates(filter *ActivityListFilter) []predicate.ActActivity {
	var preds []predicate.ActActivity
	if filter == nil {
		return preds
	}
	// 名称模糊（通配符转义，ACT-R61）
	if filter.Keyword != "" {
		kw := "%" + escapeLikeKeyword(filter.Keyword) + "%"
		preds = append(preds, predicate.ActActivity(func(s *sql.Selector) {
			s.Where(sql.Like(actactivity.FieldName, kw))
		}))
	}
	// 状态多选
	if len(filter.Statuses) > 0 {
		statuses := make([]actactivity.Status, 0, len(filter.Statuses))
		for _, st := range filter.Statuses {
			statuses = append(statuses, actactivity.Status(st))
		}
		preds = append(preds, actactivity.StatusIn(statuses...))
	}
	// 场次开始时间区间
	if filter.StartDateFrom != nil {
		preds = append(preds, actactivity.StartDateGTE(*filter.StartDateFrom))
	}
	if filter.StartDateTo != nil {
		preds = append(preds, actactivity.StartDateLTE(*filter.StartDateTo))
	}
	return preds
}

// Get 查询活动详情（仅存活；Activity 消息物理不含验证码明文）
func (r *ActivityRepo) Get(ctx context.Context, id uint32) (*actV1.Activity, error) {
	row, err := r.queryAliveRow(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.mapper.ToDTO(row), nil
}

// GetEntity 查询活动原始实体（含 qr* 字段，供 QR 链路使用）
func (r *ActivityRepo) GetEntity(ctx context.Context, id uint32) (*ent.ActActivity, error) {
	return r.queryAliveRow(ctx, id)
}

// ResolveByCode 按 activityCode 解析活动上下文（survey 数据源，闭合 TODO-02；enabled=status∈{PUBLISHED,IN_PROGRESS}）
func (r *ActivityRepo) ResolveByCode(ctx context.Context, code string) (*ent.ActActivity, error) {
	row, err := r.aliveQuery().Where(actactivity.CodeEQ(code)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("活动不存在或已结束")
		}
		r.log.Errorf("按 code 解析活动失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("resolve activity failed")
	}
	return row, nil
}

// MapByCodes 按活动编码批量查活动（DAT 场次/列装饰数据源，替代已废弃的 survey.yaml mock）。
// 仅排除已删除行、不过滤 status（历史已结束场次仍需装饰）；未命中不算错，由调用方优雅退化。
func (r *ActivityRepo) MapByCodes(ctx context.Context, codes []string) (map[string]*ent.ActActivity, error) {
	// 空入参直接返空映射，避免无谓查询
	if len(codes) == 0 {
		return map[string]*ent.ActActivity{}, nil
	}
	// 批量 IN 查询（红线：禁止循环逐条查库）
	rows, err := r.aliveQuery().Where(actactivity.CodeIn(codes...)).All(ctx)
	if err != nil {
		r.log.Errorf("按编码批量查询活动失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query activities by codes failed")
	}
	// code→活动行映射（code 全局唯一，直接覆盖写入）
	m := make(map[string]*ent.ActActivity, len(rows))
	for _, row := range rows {
		if row.Code != nil {
			m[*row.Code] = row
		}
	}
	return m, nil
}

// queryAliveRow 按 ID 查询存活活动行，未命中返业务异常
func (r *ActivityRepo) queryAliveRow(ctx context.Context, id uint32) (*ent.ActActivity, error) {
	row, err := r.aliveQuery().Where(actactivity.IDEQ(id)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("活动不存在")
		}
		r.log.Errorf("查询活动失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query activity failed")
	}
	return row, nil
}

// Create 创建活动（草稿，code + 默认 DRAFT + 系统字段）
func (r *ActivityRepo) Create(ctx context.Context, params *ActivityCreateParams) (*ActivityCreateResult, error) {
	if params == nil || params.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	now := time.Now()
	builder := r.entClient.Client().ActActivity.Create()
	// 业务字段
	r.applyCreateBusinessFields(builder, params.Data)
	// 系统字段：code / status=DRAFT / version / 操作人 / 租户 / 时间
	builder.
		SetCode(params.Code).
		SetStatus(actactivity.StatusDraft).
		SetVersion(1).
		SetDeletedToken(0).
		SetTenantID(params.TenantId).
		SetCreatedBy(params.OperatorId).
		SetUpdatedBy(params.OperatorId).
		SetCreatedAt(now).
		SetUpdatedAt(now)
	row, err := builder.Save(ctx)
	if err != nil {
		return nil, r.mapWriteError(err, "创建活动")
	}
	return &ActivityCreateResult{Id: row.ID, Code: params.Code}, nil
}

// applyCreateBusinessFields 写入创建请求中的业务字段
func (r *ActivityRepo) applyCreateBusinessFields(builder *ent.ActActivityCreate, d *actV1.Activity) {
	builder.
		SetNillableName(d.Name).
		SetNillableStartDate(normalizeDateTimestamppb(d.StartDate)).
		SetNillableEndDate(normalizeDateTimestamppb(d.EndDate)).
		SetNillablePlaceName(d.PlaceName).
		SetNillableProvince(d.Province).
		SetNillableCity(d.City).
		SetNillableDistrict(d.District).
		SetNillableAddress(d.Address).
		SetNillableLongitude(d.Longitude).
		SetNillableLatitude(d.Latitude).
		SetNillableCommunityCode(d.CommunityCode).
		SetNillableTestComboID(d.TestComboId).
		SetNillableRemark(d.Remark)
	// 未配置问卷一律留 NULL：前端「不选问卷」下发 0，若直接 SetNillable 会落 0，
	// 与 Update 路径的 ClearQuestionnaireID 口径不一致，同一逻辑态出现两种存法
	// （业务判定统一走 derefU32(...)!=0，两者等价，但 IS NULL 查询会漏）。
	if d.GetQuestionnaireId() != 0 {
		builder.SetQuestionnaireID(d.GetQuestionnaireId())
	}
}

// Update 按 mask 部分更新（乐观锁 WHERE id AND version AND 存活）
func (r *ActivityRepo) Update(ctx context.Context, params *ActivityUpdateParams) error {
	if params == nil || params.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().ActActivity.Update().
		Where(actactivity.IDEQ(params.Id), actactivity.VersionEQ(params.Version), actactivity.DeletedTokenEQ(0))
	r.applyUpdateFields(builder, params.Data, params.MaskPaths)
	builder.AddVersion(1).SetUpdatedBy(params.OperatorId).SetUpdatedAt(time.Now())
	affected, err := builder.Save(ctx)
	if err != nil {
		return r.mapWriteError(err, "更新活动")
	}
	if affected == 0 {
		return r.resolveUpdateMiss(ctx, params.Id)
	}
	return nil
}

// resolveUpdateMiss 更新命中 0 行：存活存在→版本冲突；否则不存在
func (r *ActivityRepo) resolveUpdateMiss(ctx context.Context, id uint32) error {
	exists, err := r.aliveQuery().Where(actactivity.IDEQ(id)).Exist(ctx)
	if err != nil {
		r.log.Errorf("更新冲突判定查询失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("update activity failed")
	}
	if exists {
		return adminV1.ErrorBadRequest("数据已被他人修改，请刷新后重试")
	}
	return adminV1.ErrorNotFound("活动不存在")
}

// applyUpdateFields 按 mask 白名单逐字段应用（场次/问卷/组合发布后不可改由 service 状态拦截保证）
func (r *ActivityRepo) applyUpdateFields(builder *ent.ActActivityUpdate, d *actV1.Activity, paths []string) {
	for _, p := range paths {
		switch p {
		case "name":
			builder.SetNillableName(d.Name)
		case "startDate":
			builder.SetNillableStartDate(normalizeDateTimestamppb(d.StartDate))
		case "endDate":
			builder.SetNillableEndDate(normalizeDateTimestamppb(d.EndDate))
		case "placeName":
			builder.SetNillablePlaceName(d.PlaceName)
		case "province":
			builder.SetNillableProvince(d.Province)
		case "city":
			builder.SetNillableCity(d.City)
		case "district":
			builder.SetNillableDistrict(d.District)
		case "address":
			builder.SetNillableAddress(d.Address)
		case "longitude":
			builder.SetNillableLongitude(d.Longitude)
		case "latitude":
			builder.SetNillableLatitude(d.Latitude)
		case "communityCode":
			builder.SetNillableCommunityCode(d.CommunityCode)
		case "questionnaireId":
			// 问卷可解除关联（活动-问卷解耦，计划 203834）：mask 命中且值为 nil/0 视为「清空关联」，
			// 否则 SetNillable 对 nil 是 no-op，前端清空后仍会保留旧问卷永远解不开
			if d.QuestionnaireId == nil || d.GetQuestionnaireId() == 0 {
				builder.ClearQuestionnaireID()
			} else {
				builder.SetQuestionnaireID(d.GetQuestionnaireId())
			}
		case "testComboId":
			builder.SetNillableTestComboID(d.TestComboId)
		case "remark":
			builder.SetNillableRemark(d.Remark)
		}
	}
}

// Delete 逻辑删除（仅草稿态由 service 保证；repo 仅按存活条件置 deleted_token）
func (r *ActivityRepo) Delete(ctx context.Context, id uint32, operatorId uint32) error {
	affected, err := r.entClient.Client().ActActivity.Update().
		Where(actactivity.IDEQ(id), actactivity.DeletedTokenEQ(0)).
		SetDeletedAt(time.Now()).
		SetDeletedToken(uint64(id)).
		SetDeletedBy(operatorId).
		Save(ctx)
	if err != nil {
		r.log.Errorf("删除活动失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete activity failed")
	}
	if affected == 0 {
		return adminV1.ErrorNotFound("活动不存在")
	}
	return nil
}

// Publish 发布活动事务：写问卷/组合快照 + QR 字段 + 条件更新 DRAFT→PUBLISHED（affected=0→已发布，ACT-R34）
func (r *ActivityRepo) Publish(ctx context.Context, params *ActivityPublishParams) error {
	if params == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	now := time.Now()
	return r.withTx(ctx, func(tx *ent.Tx) error {
		// ① 写问卷快照（content 经 nillableJSON 归一，RR-JSON-01）
		// 活动可不配置问卷（计划 203834 解耦）：Questionnaire 为 nil 时跳过，不写空快照行；
		// 组合快照（②）仍必填，nil 会被 writeSnapshotInTx 判为 400。
		if params.Questionnaire != nil {
			if err := r.writeSnapshotInTx(ctx, tx, params.Id, params.OperatorId, params.Questionnaire, "questionnaire"); err != nil {
				return err
			}
		}
		// ② 写组合快照
		if err := r.writeSnapshotInTx(ctx, tx, params.Id, params.OperatorId, params.TestCombo, "test_combo"); err != nil {
			return err
		}
		// ③ 条件更新 DRAFT→PUBLISHED + QR 字段 + 发布留痕（affected=0→并发已发布）
		affected, err := tx.ActActivity.Update().
			Where(actactivity.IDEQ(params.Id), actactivity.StatusEQ(actactivity.StatusDraft), actactivity.VersionEQ(params.Version)).
			SetStatus(actactivity.StatusPublished).
			SetNillableQrVerifyCode(trans.Ptr(params.QrVerifyCode)).
			SetQrImageURL(params.QrImageUrl).
			SetQrRefreshedAt(now).
			SetQrRefreshedBy(params.OperatorId).
			SetPublishedAt(now).
			SetPublishedBy(params.OperatorId).
			AddVersion(1).
			Save(ctx)
		if err != nil {
			return r.mapWriteError(err, "发布活动")
		}
		if affected == 0 {
			return adminV1.ErrorConflict("活动已发布")
		}
		return nil
	})
}

// writeSnapshotInTx 事务内写一条快照（questionnaire→sys_act_questionnaire_snapshots，test_combo→sys_act_test_combo_snapshots）
func (r *ActivityRepo) writeSnapshotInTx(ctx context.Context, tx *ent.Tx, activityId, operatorId uint32, p *SnapshotPayload, kind string) error {
	if p == nil {
		return adminV1.ErrorBadRequest("快照内容缺失")
	}
	now := time.Now()
	contentPtr := nillableJSON(&p.Content)
	switch kind {
	case "questionnaire":
		builder := tx.ActQuestionnaireSnapshot.Create().
			SetActivityID(activityId).
			SetSourceID(p.SourceID).
			SetSourceStructVersion(p.SourceStructVersion).
			SetSnapshotAt(now).
			SetSnapshotBy(operatorId)
		if contentPtr != nil {
			builder.SetContent(*contentPtr)
		}
		if err := builder.Exec(ctx); err != nil {
			return r.mapWriteError(err, "写问卷快照")
		}
	case "test_combo":
		builder := tx.ActTestComboSnapshot.Create().
			SetActivityID(activityId).
			SetSourceID(p.SourceID).
			SetSourceStructVersion(p.SourceStructVersion).
			SetSnapshotAt(now).
			SetSnapshotBy(operatorId)
		if contentPtr != nil {
			builder.SetContent(*contentPtr)
		}
		if err := builder.Exec(ctx); err != nil {
			return r.mapWriteError(err, "写组合快照")
		}
	}
	return nil
}

// Close 关闭活动（条件更新 status∈{PUBLISHED,IN_PROGRESS}→CLOSED，affected=0→已关闭，ACT-R59）
func (r *ActivityRepo) Close(ctx context.Context, id, version, operatorId uint32) error {
	now := time.Now()
	affected, err := r.entClient.Client().ActActivity.Update().
		Where(actactivity.IDEQ(id), actactivity.StatusIn(actactivity.StatusPublished, actactivity.StatusInProgress), actactivity.VersionEQ(version)).
		SetStatus(actactivity.StatusClosed).
		SetClosedAt(now).
		SetClosedBy(operatorId).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		return r.mapWriteError(err, "关闭活动")
	}
	if affected == 0 {
		return adminV1.ErrorConflict("活动已关闭")
	}
	return nil
}

// TransitionByTimer 定时任务状态流转（条件更新 WHERE status=from→to，affected=0 跳过，ACT-R03/RR-TIMER-01）
func (r *ActivityRepo) TransitionByTimer(ctx context.Context, id uint32, from, to actactivity.Status) (bool, error) {
	affected, err := r.entClient.Client().ActActivity.Update().
		Where(actactivity.IDEQ(id), actactivity.StatusEQ(from)).
		SetStatus(to).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("定时状态流转失败 activity=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("transition activity failed")
	}
	return affected > 0, nil
}

// ListByStatusAndDate 定时任务扫描：指定状态 + 日期边界（北京时区今天 00:00），返回待流转活动 ID 列表（批量，禁逐条）。
// 前提：start_date/end_date 已归一为当天 00:00（见 normalizeDateTimestamppb）。
//   - start_date：start_date ≤ 边界（startDate ≤ 今天）→ 已发布转进行中
//   - end_date：end_date < 边界（end_date ≤ 昨天）→ 进行中转已结束（endDate 当天全天进行中、次日 0 点结束）
func (r *ActivityRepo) ListByStatusAndDate(ctx context.Context, status actactivity.Status, dateField string, boundary time.Time) ([]uint32, error) {
	var ids []uint32
	q := r.aliveQuery().Where(actactivity.StatusEQ(status))
	// 按日期字段过滤（start_date 用非严格 ≤，end_date 用严格 <，匹配上述语义）
	switch dateField {
	case "start_date":
		q = q.Where(actactivity.StartDateLTE(boundary))
	case "end_date":
		q = q.Where(actactivity.EndDateLT(boundary))
	default:
		return nil, adminV1.ErrorBadRequest("invalid date field")
	}
	rows, err := q.Select(actactivity.FieldID).All(ctx)
	if err != nil {
		r.log.Errorf("定时扫描活动失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("scan activity failed")
	}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids, nil
}

// RefreshQrCode 刷新验证码（事务内行锁读旧码→覆盖新码，ACT-R12；返回旧码与活动名供审计/海报提示）
func (r *ActivityRepo) RefreshQrCode(ctx context.Context, id, operatorId uint32, newCode string) (oldCode, name string, err error) {
	err = r.withTx(ctx, func(tx *ent.Tx) error {
		row, err := r.lockAliveRow(ctx, tx, id)
		if err != nil {
			return err
		}
		oldCode = derefString(row.QrVerifyCode)
		name = derefString(row.Name)
		return tx.ActActivity.UpdateOneID(id).
			SetQrVerifyCode(newCode).
			SetQrRefreshedAt(time.Now()).
			SetQrRefreshedBy(operatorId).
			Exec(ctx)
	})
	return
}

// lockAliveRow 事务内行锁读存活活动（ForUpdate 串行化并发刷新）
func (r *ActivityRepo) lockAliveRow(ctx context.Context, tx *ent.Tx, id uint32) (*ent.ActActivity, error) {
	row, err := tx.ActActivity.Query().
		Where(actactivity.IDEQ(id), actactivity.DeletedTokenEQ(0)).
		ForUpdate().Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("活动不存在")
		}
		r.log.Errorf("行锁查询活动失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("refresh qrcode failed")
	}
	return row, nil
}

// LockByCodeInTx 事务内按 activityCode FOR UPDATE 锁存活活动行（C-3 互斥,切源自 bindingRepo.GetForUpdateInTx）。
// 未命中返回 (nil,nil),由调用方做 nil 守卫（对齐 binding 语义；RR-L02:仅 Only 禁带聚合）。
func (r *ActivityRepo) LockByCodeInTx(ctx context.Context, tx *ent.Tx, code string) (*ent.ActActivity, error) {
	// 锁存活行:code 命中 + 未删除
	row, err := tx.ActActivity.Query().
		Where(actactivity.CodeEQ(code), actactivity.DeletedTokenEQ(0)).
		ForUpdate().
		Only(ctx)
	if err != nil {
		// 未命中不报错,退化由调用方处理
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("按 code 行锁活动失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("lock activity by code failed")
	}
	return row, nil
}

// UpdateTestComboInTx 事务内换绑 test_combo_id（须已持 LockByCodeInTx 锁且守卫通过;切源自 bindingRepo.UpdateComboInTx）。
// 递增 version 维持 BR-06 乐观锁链（与 Update/Publish/Close 一致）。
func (r *ActivityRepo) UpdateTestComboInTx(ctx context.Context, tx *ent.Tx, id, comboID, operatorId uint32) error {
	// 递增 version 保乐观锁链不断裂
	return tx.ActActivity.UpdateOneID(id).
		SetTestComboID(comboID).
		SetUpdatedBy(operatorId).
		SetUpdatedAt(time.Now()).
		AddVersion(1).
		Exec(ctx)
}

// GetByCodeOrNil 按 code 读存活活动行,未命中或 NotFound 返回 (nil,nil)（读路径优雅退化,切源自 bindingRepo.GetByActivity 的 nil 语义）。
func (r *ActivityRepo) GetByCodeOrNil(ctx context.Context, code string) (*ent.ActActivity, error) {
	// 仅查存活行
	row, err := r.aliveQuery().Where(actactivity.CodeEQ(code)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("按 code 查询活动失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query activity by code failed")
	}
	return row, nil
}

// UpdateQrImageUrl 回填二维码成品图地址（发布时 PNG 异步生成完成回写；不递增 version）
func (r *ActivityRepo) UpdateQrImageUrl(ctx context.Context, id uint32, imageUrl string) error {
	_, err := r.entClient.Client().ActActivity.Update().
		Where(actactivity.IDEQ(id), actactivity.DeletedTokenEQ(0)).
		SetQrImageURL(imageUrl).
		Save(ctx)
	if err != nil {
		r.log.Errorf("回填活动二维码图片失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("update qr image url failed")
	}
	return nil
}

// withTx 事务封装（失败回滚，成功提交）
func (r *ActivityRepo) withTx(ctx context.Context, fn func(tx *ent.Tx) error) error {
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		r.log.Errorf("开启事务失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("begin tx failed")
	}
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err = tx.Commit(); err != nil {
		r.log.Errorf("提交事务失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("commit tx failed")
	}
	return nil
}

// mapWriteError 写库错误映射：唯一冲突按索引名区分，其余系统异常
func (r *ActivityRepo) mapWriteError(err error, action string) error {
	if err == nil {
		return nil
	}
	if isUniqueViolation(err) {
		// 活动编码存活唯一（uix_sys_act_tenant_code_del）
		return adminV1.ErrorBadRequest("活动编码已存在")
	}
	r.log.Errorf("%s失败: %s", action, err.Error())
	return adminV1.ErrorInternalServerError("%s失败", action)
}

// cstAct 北京时区（场次日期语义以北京时间为准；与项目惯例 time.FixedZone("CST", 8*3600) 一致）
var cstAct = time.FixedZone("CST", 8*3600)

// normalizeDateTimestamppb proto Timestamp → 归一到北京时区当天 00:00:00 的 *time.Time（nil 安全）。
// 场次仅存日期语义：无论前端传入何种时分秒，统一截断为当天 0 点（ACT 日期归一决策）。
func normalizeDateTimestamppb(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	// 转入北京时区后截断到当天 0 点
	t := ts.AsTime().In(cstAct)
	d0 := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, cstAct)
	return &d0
}
