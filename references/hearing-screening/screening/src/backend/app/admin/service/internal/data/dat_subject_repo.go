package data

import (
	"context"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/devicefile"
	"go-wind-admin/app/admin/service/internal/data/ent/folsubjectjourney"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/subject"
)

// SubjectRepo 受试记录仓储(C 端 CQUE-02/03 + admin 端 DAT 扩展)。
// C 端 bespoke 读路径返回 *ent.Subject(错误码 mobileV1);
// admin 端 DAT 读路径走 go-crud 泛型分页(DTO=screeningV1.SubjectRecord,错误码 adminV1)。
type SubjectRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	// DAT admin 读路径:泛型分页 + 枚举转换(计划 220945 任务 0006)
	mapper           *mapper.CopierMapper[screeningV1.SubjectRecord, ent.Subject]
	journeyConverter *mapper.EnumTypeConverter[screeningV1.JourneyStatus, subject.JourneyStatus]
	genderConverter  *mapper.EnumTypeConverter[screeningV1.Gender, subject.Gender]
	repository       *entCrud.Repository[
		ent.SubjectQuery, ent.SubjectSelect,
		ent.SubjectCreate, ent.SubjectCreateBulk,
		ent.SubjectUpdate, ent.SubjectUpdateOne,
		ent.SubjectDelete,
		predicate.Subject,
		screeningV1.SubjectRecord, ent.Subject,
	]
}

// NewSubjectRepo 构造受试记录仓储。
func NewSubjectRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *SubjectRepo {
	r := &SubjectRepo{
		log:       ctx.NewLoggerHelper("dat/subject/repo"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[screeningV1.SubjectRecord, ent.Subject](),
		// 旅程状态枚举转换器
		journeyConverter: mapper.NewEnumTypeConverter[screeningV1.JourneyStatus, subject.JourneyStatus](
			screeningV1.JourneyStatus_name,
			screeningV1.JourneyStatus_value,
		),
		// 性别枚举转换器
		genderConverter: mapper.NewEnumTypeConverter[screeningV1.Gender, subject.Gender](
			screeningV1.Gender_name,
			screeningV1.Gender_value,
		),
	}
	r.repository = entCrud.NewRepository[
		ent.SubjectQuery, ent.SubjectSelect,
		ent.SubjectCreate, ent.SubjectCreateBulk,
		ent.SubjectUpdate, ent.SubjectUpdateOne,
		ent.SubjectDelete,
		predicate.Subject,
		screeningV1.SubjectRecord, ent.Subject,
	](r.mapper)
	// 共享 Time converter(必备)
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 枚举 converter 走共享助手(RR-MAP-01:值型↔指针全组合,防 List 枚举退化 null)
	r.mapper.AppendConverters(enumConverterPairs(r.journeyConverter))
	r.mapper.AppendConverters(enumConverterPairs(r.genderConverter))
	return r
}

// Client 暴露 ent client(供 service 跨表事务 data.WithTx 使用)。
func (r *SubjectRepo) Client() *entCrud.EntClient[*ent.Client] {
	return r.entClient
}

// GetByActivityAndUser 按活动+微信用户取签到记录(签到幂等 SELECT)。
// 未命中返回 (nil,nil)——调用方据 nil 判定需新建。
func (r *SubjectRepo) GetByActivityAndUser(ctx context.Context, activityCode string, wechatUserID uint32) (*ent.Subject, error) {
	// 幂等查询:同活动同微信用户仅一条签到
	entity, err := r.entClient.Client().Subject.Query().
		Where(
			subject.ActivityCodeEQ(activityCode),
			subject.WechatUserIDEQ(wechatUserID),
		).
		Only(ctx)
	if err != nil {
		// 未签到(幂等语义:不是错误)
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("query subject by activity+user failed: %s", err.Error())
		return nil, mobileV1.ErrorInternalServerError("query data failed")
	}
	return entity, nil
}

// GetByID 按 ID 取签到记录(归属校验用;未命中 ErrorNotFound)。
func (r *SubjectRepo) GetByID(ctx context.Context, id uint32) (*ent.Subject, error) {
	entity, err := r.entClient.Client().Subject.Query().
		Where(subject.IDEQ(id)).
		Only(ctx)
	if err != nil {
		// 未命中归属校验直接 404
		if ent.IsNotFound(err) {
			return nil, mobileV1.ErrorNotFound("subject not found")
		}
		r.log.Errorf("query subject failed: %s", err.Error())
		return nil, mobileV1.ErrorInternalServerError("query data failed")
	}
	return entity, nil
}

// GetSubjectIDByJourneyID 按旅程 ID（journey 主键 = subject_record_id）反查 subject_id。
// 门店端核销记录传 subjectRecordId（journey ID）调 GetAllResults 时的 fallback 解析。
// 未命中返回 0（非 error）。
func (r *SubjectRepo) GetSubjectIDByJourneyID(ctx context.Context, journeyID uint32) (uint32, error) {
	row, err := r.entClient.Client().FolSubjectJourney.Query().
		Where(folsubjectjourney.IDEQ(journeyID), folsubjectjourney.DeletedTokenEQ(0)).
		Select(folsubjectjourney.FieldSubjectID).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, nil
		}
		return 0, err
	}
	return row.SubjectID, nil
}

// ListByIDs 批量按 ID 查受试者签到记录(FOL 名单 enrichment：subject_id→subject_no/wechat_user_id；一次性 IN，禁逐条)。
func (r *SubjectRepo) ListByIDs(ctx context.Context, ids []uint32) (ent.Subjects, error) {
	// 空集短路
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.entClient.Client().Subject.Query().Where(subject.IDIn(ids...)).All(ctx)
	if err != nil {
		r.log.Errorf("批量查询受试者失败: %s", err.Error())
		return nil, mobileV1.ErrorInternalServerError("query subjects failed")
	}
	return rows, nil
}

// ListReportedPage 存量分流补偿扫描:journey_status=REPORTED 游标分页(id 升序,一次一页禁逐条;
// RPT 计划 055937 设计 §3.8.4——REPORTED 只能经报告成功写入,必有成功版本)。
func (r *SubjectRepo) ListReportedPage(ctx context.Context, cursorId uint32, limit int) (ent.Subjects, error) {
	rows, err := r.entClient.Client().Subject.Query().
		Where(
			subject.JourneyStatusEQ(subject.JourneyStatusReported),
			subject.IDGT(cursorId),
			subject.DeletedAtIsNil(),
		).
		Order(ent.Asc(subject.FieldID)).
		Limit(limit).
		All(ctx)
	if err != nil {
		r.log.Errorf("补偿扫描 REPORTED 存量失败 cursor=%d: %s", cursorId, err.Error())
		return nil, adminV1.ErrorInternalServerError("scan reported subjects failed")
	}
	return rows, nil
}

// ListIDsBySubjectNoLike 按编号模糊查 subject_id 集合(FOL 名单关键字过滤，DB 级保证分页正确)。
func (r *SubjectRepo) ListIDsBySubjectNoLike(ctx context.Context, keyword string) ([]uint32, error) {
	// 空关键字短路
	if keyword == "" {
		return nil, nil
	}
	rows, err := r.entClient.Client().Subject.Query().
		Where(subject.SubjectNoContains(keyword)).
		Select(subject.FieldID).All(ctx)
	if err != nil {
		r.log.Errorf("按编号模糊查受试者失败: %s", err.Error())
		return nil, mobileV1.ErrorInternalServerError("search subjects failed")
	}
	ids := make([]uint32, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// ListIDsByWechatUserID 按微信用户查其全部签到记录 ID（C 端 mobile 核销码：wechat_user_id→subjects→journeys）。
func (r *SubjectRepo) ListIDsByWechatUserID(ctx context.Context, wechatUserID uint32) ([]uint32, error) {
	rows, err := r.entClient.Client().Subject.Query().
		Where(subject.WechatUserIDEQ(wechatUserID)).
		Select(subject.FieldID).All(ctx)
	if err != nil {
		r.log.Errorf("按微信用户查受试者失败: %s", err.Error())
		return nil, mobileV1.ErrorInternalServerError("query subjects failed")
	}
	ids := make([]uint32, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// Create 新建签到记录(tenant_id 由 service 显式写入;失败返 raw err 供调用方 catch 唯一冲突)。
func (r *SubjectRepo) Create(ctx context.Context, s *ent.Subject) (*ent.Subject, error) {
	// 显式时间戳(mixin.TimeAt 无默认值,不设则落 NULL——场次聚合 Min(created_at) 依赖本列)
	now := time.Now()
	// tenant_id 由 service 显式 SetTenantID 写入(SystemViewer 不自动注入)
	created, err := r.entClient.Client().Subject.Create().
		SetSubjectNo(s.SubjectNo).
		SetWechatUserID(s.WechatUserID).
		SetNillableActivityID(s.ActivityID).
		SetActivityCode(s.ActivityCode).
		SetQuestionnaireID(s.QuestionnaireID).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetNillableTenantID(s.TenantID).
		Save(ctx)
	if err != nil {
		// 唯一冲突(23505)交由调用方 catch ent.IsConstraintError
		r.log.Errorf("create subject failed: %s", err.Error())
		return nil, err
	}
	return created, nil
}

// SetConsent 写知情同意(幂等:仅 consent_at 为空时写,保留首次同意时间)。
func (r *SubjectRepo) SetConsent(ctx context.Context, id uint32, policyVersion string) error {
	// 幂等守卫:WHERE consent_at IS NIL,已同意则 rows=0 no-op
	now := time.Now()
	rows, err := r.entClient.Client().Subject.Update().
		Where(subject.IDEQ(id), subject.ConsentAtIsNil()).
		SetConsentAt(now).
		SetUpdatedAt(now).
		SetNillableConsentPolicyVersion(trans.Ptr(policyVersion)).
		Save(ctx)
	if err != nil {
		r.log.Errorf("set consent failed: %s", err.Error())
		return mobileV1.ErrorInternalServerError("update data failed")
	}
	// rows=0 表示已同意(幂等 no-op),不报错
	_ = rows
	return nil
}

// ==================== DAT 模块扩展(计划 220945 任务 0003) ====================
// 以下方法服务 admin 侧 DAT 模块与 SubjectRecordMatcher 实装;
// 错误码用 adminV1(matcher 消费的 GetBySubjectNo 例外:返 raw err,DEV 侧自有重试语义)。

// GetBySubjectNo 按 HS 编号精确查受试记录(trim+大写归一;未命中返回 (nil,nil))。
// matcher 实装与手动关联候选检索消费;全局唯一索引保证至多一条。
func (r *SubjectRepo) GetBySubjectNo(ctx context.Context, subjectNo string) (*ent.Subject, error) {
	// 归一化:去首尾空白 + 统一大写(现场手输容错)
	no := strings.ToUpper(strings.TrimSpace(subjectNo))
	if no == "" {
		return nil, nil
	}
	entity, err := r.entClient.Client().Subject.Query().
		Where(subject.SubjectNoEQ(no)).
		Only(ctx)
	if err != nil {
		// 未命中不是错误(matcher 语义:进待关联池)
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("query subject by subject_no failed: %s", err.Error())
		return nil, err
	}
	return entity, nil
}

// advanceJourneyWith 条件推进核心:目标 rank 更高才更新(max 语义,SR-5)。
// 返回是否实际推进;rows=0=已达/已过目标态(幂等成功,非错误)。
func advanceJourneyWith(ctx context.Context, c *ent.SubjectClient, id uint32, target subject.JourneyStatus) (bool, error) {
	// 目标态的更低 rank 集合(非法目标→空集→no-op)
	below := JourneyStatesBelow(target)
	if len(below) == 0 {
		return false, nil
	}
	// 条件 UPDATE:仅当前态 rank 更低才推进
	rows, err := c.Update().
		Where(subject.IDEQ(id), subject.JourneyStatusIn(below...)).
		SetJourneyStatus(target).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}

// AdvanceJourney 非事务条件推进(状态列唯一写入口之一;禁止任何调用方直写状态列)。
func (r *SubjectRepo) AdvanceJourney(ctx context.Context, id uint32, target subject.JourneyStatus) (bool, error) {
	advanced, err := advanceJourneyWith(ctx, r.entClient.Client().Subject, id, target)
	if err != nil {
		r.log.Errorf("advance journey failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("advance journey failed")
	}
	return advanced, nil
}

// AdvanceJourneyInTx 事务内条件推进(答卷埋点/首条检测结果/完成检测在各自事务内调用)。
func (r *SubjectRepo) AdvanceJourneyInTx(ctx context.Context, tx *ent.Tx, id uint32, target subject.JourneyStatus) (bool, error) {
	advanced, err := advanceJourneyWith(ctx, tx.Subject, id, target)
	if err != nil {
		r.log.Errorf("advance journey in tx failed: %s", err.Error())
		return false, err
	}
	return advanced, nil
}

// SessionAgg 场次聚合行(DAT-01 场次清单数据源:distinct activity_code + 人数 + 最早签到)。
// EarliestAt 用指针:存量行 created_at 可能为 NULL(TimeAt 无默认值的历史遗留),
// MIN 全 NULL 时扫描为 nil,由 service 层 D-8 兜底(code 日期段解析失败且无签到时间→场次仍展示)。
type SessionAgg struct {
	ActivityCode string     `json:"activity_code"` // 场次编码
	SubjectCount uint32     `json:"count"`         // 受试人数
	EarliestAt   *time.Time `json:"min"`           // 最早签到时间(可空,6 个月口径 D-8 兜底)
}

// AggregateSessions 按 activity_code 聚合场次(一次 GROUP BY,禁 N+1;租户过滤由 viewer 注入)。
func (r *SubjectRepo) AggregateSessions(ctx context.Context) ([]*SessionAgg, error) {
	var rows []*SessionAgg
	// GROUP BY activity_code 聚合人数与最早签到
	err := r.entClient.Client().Subject.Query().
		GroupBy(subject.FieldActivityCode).
		Aggregate(ent.Count(), ent.Min(subject.FieldCreatedAt)).
		Scan(ctx, &rows)
	if err != nil {
		r.log.Errorf("aggregate sessions failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("aggregate sessions failed")
	}
	return rows, nil
}

// SubjectListFilter 列表附加过滤(服务端剥离键;DSL 无 OR/跨表语义,由仓储预置查询条件)。
type SubjectListFilter struct {
	Keyword        string // 关键字(姓名/HS 号/手机号三字段前缀 OR;空=不过滤)
	HasDeviceFile  *bool  // 有无设备文件关联(EXISTS 子查询;nil=不过滤)
	AcceptFollowUp *bool  // 是否接受回访(三态 bool;nil=不过滤,前端字符串"true"/"false"宽松解析)
}

// applyKeywordFilter 关键字三字段 OR 前缀过滤(姓名/HS 号/手机号,PRD DAT-01 前缀匹配口径)。
func applyKeywordFilter(builder *ent.SubjectQuery, keyword string) {
	if keyword == "" {
		return
	}
	builder.Where(subject.Or(
		subject.SubjectNoHasPrefix(keyword),
		subject.NameHasPrefix(keyword),
		subject.PhoneHasPrefix(keyword),
	))
}

// applyDeviceFileFilter 有无设备文件关联过滤(EXISTS/NOT EXISTS 子查询,免 JOIN;计划 555193 任务 0001)。
func applyDeviceFileFilter(builder *ent.SubjectQuery, hasDeviceFile *bool) {
	if hasDeviceFile == nil {
		return
	}
	builder.Where(func(s *sql.Selector) {
		// EXISTS(SELECT 1 FROM dev_device_files f WHERE f.subject_record_id = 本行 id)
		files := sql.Table(devicefile.Table)
		sub := sql.Select().From(files).
			Where(sql.ColumnsEQ(files.C(devicefile.FieldSubjectRecordID), s.C(subject.FieldID)))
		if *hasDeviceFile {
			s.Where(sql.Exists(sub))
		} else {
			s.Where(sql.NotExists(sub))
		}
	})
}

// applySubjectListFilter 附加过滤统一入口(keyword + 有无设备文件 + 是否接受回访)。
func applySubjectListFilter(builder *ent.SubjectQuery, filter SubjectListFilter) {
	applyKeywordFilter(builder, filter.Keyword)
	applyDeviceFileFilter(builder, filter.HasDeviceFile)
	applyAcceptFollowUpFilter(builder, filter.AcceptFollowUp)
}

// applyAcceptFollowUpFilter 是否接受回访等值过滤(nil=不过滤;bool 字段经服务端剥离解析,避免 DSL 字符串值失效)。
func applyAcceptFollowUpFilter(builder *ent.SubjectQuery, acceptFollowUp *bool) {
	if acceptFollowUp == nil {
		return
	}
	builder.Where(subject.AcceptFollowUpEQ(*acceptFollowUp))
}

// ListPaged DAT 列表分页查询(过滤/检索经 PagingRequest query DSL + 附加过滤;租户过滤由 viewer 注入)。
func (r *SubjectRepo) ListPaged(ctx context.Context, req *paginationV1.PagingRequest, filter SubjectListFilter) (*screeningV1.ListSubjectRecordResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().Subject.Query()
	// 附加过滤(DSL 无 OR/跨表语义,服务端预置)
	applySubjectListFilter(builder, filter)
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		r.log.Errorf("list subject records failed: %s", err.Error())
		return nil, err
	}
	if ret == nil {
		return &screeningV1.ListSubjectRecordResponse{Total: 0, Items: nil}, nil
	}
	return &screeningV1.ListSubjectRecordResponse{Total: ret.Total, Items: ret.Items}, nil
}

// ListEntitiesPaged 实体级分页查询(导出 worker 用:同一 query DSL 选择器 + 附加过滤,返回 ent 行免 DTO 往返)。
func (r *SubjectRepo) ListEntitiesPaged(ctx context.Context, req *paginationV1.PagingRequest, filter SubjectListFilter) ([]*ent.Subject, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().Subject.Query()
	applySubjectListFilter(builder, filter)
	// 复用 go-crud 选择器构建(过滤/排序/分页与列表同源)
	whereSelectors, querySelectors, err := r.repository.BuildListSelectorWithPaging(builder, req)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("invalid query")
	}
	if len(whereSelectors) != 0 {
		builder.Modify(whereSelectors...)
	}
	if len(querySelectors) != 0 {
		builder.Modify(querySelectors...)
	}
	rows, err := builder.All(ctx)
	if err != nil {
		r.log.Errorf("list subject entities failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query subjects failed")
	}
	return rows, nil
}

// CountPaged 同一 query DSL 的计数(导出预检 ≤50000;附加过滤同源)。
func (r *SubjectRepo) CountPaged(ctx context.Context, req *paginationV1.PagingRequest, filter SubjectListFilter) (int, error) {
	if req == nil {
		return 0, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().Subject.Query()
	applySubjectListFilter(builder, filter)
	whereSelectors, _, err := r.repository.BuildListSelectorWithPaging(builder, req)
	if err != nil {
		return 0, adminV1.ErrorBadRequest("invalid query")
	}
	if len(whereSelectors) != 0 {
		builder.Modify(whereSelectors...)
	}
	n, err := builder.Count(ctx)
	if err != nil {
		r.log.Errorf("count subjects failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("count subjects failed")
	}
	return n, nil
}

// LatestQuestionnaireIDByActivity 场次最新签到行的问卷 ID(导出问卷列头兜底,D-7 库内为主)。
func (r *SubjectRepo) LatestQuestionnaireIDByActivity(ctx context.Context, activityCode string) (uint32, error) {
	row, err := r.entClient.Client().Subject.Query().
		Where(subject.ActivityCodeEQ(activityCode)).
		Order(ent.Desc(subject.FieldID)).
		First(ctx)
	if err != nil {
		// 空场次:0 表示无问卷
		if ent.IsNotFound(err) {
			return 0, nil
		}
		r.log.Errorf("latest questionnaire by activity failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("query subjects failed")
	}
	return row.QuestionnaireID, nil
}

// GetRecord DAT 详情查询(view_mask 裁剪;未命中由泛型层返回 NotFound)。
func (r *SubjectRepo) GetRecord(ctx context.Context, req *screeningV1.GetSubjectRecordRequest) (*screeningV1.SubjectRecord, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().Subject.Query()
	var whereCond []func(s *sql.Selector)
	// 按 ID 查询
	switch req.QueryBy.(type) {
	default:
	case *screeningV1.GetSubjectRecordRequest_Id:
		whereCond = append(whereCond, func(s *sql.Selector) {
			s.Where(sql.EQ(subject.FieldID, req.GetId()))
		})
	}
	dto, err := r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
	if err != nil {
		return nil, err
	}
	return dto, nil
}

// GetEntityAdmin admin 端按 ID 取受试记录实体(未命中返回 (nil,nil);错误码 adminV1)。
func (r *SubjectRepo) GetEntityAdmin(ctx context.Context, id uint32) (*ent.Subject, error) {
	entity, err := r.entClient.Client().Subject.Query().
		Where(subject.IDEQ(id)).
		Only(ctx)
	if err != nil {
		// 未命中交调用方按业务语义处置
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("get subject entity failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query subject failed")
	}
	return entity, nil
}

// UpdateBasicInfo 基础信息编辑(乐观锁 BR-06):
// 条件 UPDATE WHERE id AND lock_version,命中则 lock_version+1;
// rows=0 时区分记录不存在(404)与版本冲突(409 "数据已被他人修改")。
// apply 回调仅允许设置基础信息组字段(白名单由 service 层把关)。
func (r *SubjectRepo) UpdateBasicInfo(
	ctx context.Context,
	id, lockVersion uint32, operator *uint32,
	apply func(*ent.SubjectUpdate),
) error {
	builder := r.entClient.Client().Subject.Update().
		Where(subject.IDEQ(id), subject.LockVersionEQ(lockVersion)).
		SetLockVersion(lockVersion + 1).
		SetUpdatedAt(time.Now()).
		SetNillableUpdatedBy(operator)
	// 业务字段由调用方白名单回调设置
	apply(builder)
	rows, err := builder.Save(ctx)
	if err != nil {
		r.log.Errorf("update subject basic info failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("update subject failed")
	}
	// 命中即成功
	if rows > 0 {
		return nil
	}
	// rows=0:区分不存在与版本冲突
	exist, eerr := r.entClient.Client().Subject.Query().Where(subject.IDEQ(id)).Exist(ctx)
	if eerr != nil {
		r.log.Errorf("check subject exist failed: %s", eerr.Error())
		return adminV1.ErrorInternalServerError("update subject failed")
	}
	if !exist {
		return adminV1.ErrorNotFound("受试记录不存在")
	}
	return adminV1.ErrorConflict("数据已被他人修改，请刷新后重试")
}

// ListIDsByActivity 按场次取全部受试记录 ID(绑定即补回填的文件圈选,一次查询)。
func (r *SubjectRepo) ListIDsByActivity(ctx context.Context, activityCode string) ([]uint32, error) {
	ids, err := r.entClient.Client().Subject.Query().
		Where(subject.ActivityCodeEQ(activityCode)).
		IDs(ctx)
	if err != nil {
		r.log.Errorf("list subject ids by activity failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query subjects failed")
	}
	return ids, nil
}

// BumpLockVersionInTx 事务内乐观锁版本闸门(检测录入 BatchSave 用):
// 条件 UPDATE WHERE id AND lock_version → +1;rows=0=版本冲突(调用方回滚整个事务)。
func (r *SubjectRepo) BumpLockVersionInTx(ctx context.Context, tx *ent.Tx, id, lockVersion uint32, operator *uint32) (bool, error) {
	rows, err := tx.Subject.Update().
		Where(subject.IDEQ(id), subject.LockVersionEQ(lockVersion)).
		SetLockVersion(lockVersion + 1).
		SetUpdatedAt(time.Now()).
		SetNillableUpdatedBy(operator).
		Save(ctx)
	if err != nil {
		r.log.Errorf("bump lock version failed: %s", err.Error())
		return false, err
	}
	return rows > 0, nil
}

// SetScreenedAtInTx 事务内写筛查时间(完成检测 SR-4;乐观锁条件更新,rows=0=版本冲突)。
// 状态推进不在此处——journey 列唯一入口是 AdvanceJourneyInTx(红线)。
func (r *SubjectRepo) SetScreenedAtInTx(
	ctx context.Context, tx *ent.Tx,
	id, lockVersion uint32, screenedAt time.Time, operator *uint32,
) (bool, error) {
	rows, err := tx.Subject.Update().
		Where(subject.IDEQ(id), subject.LockVersionEQ(lockVersion)).
		SetScreenedAt(screenedAt).
		SetLockVersion(lockVersion + 1).
		SetUpdatedAt(time.Now()).
		SetNillableUpdatedBy(operator).
		Save(ctx)
	if err != nil {
		r.log.Errorf("set screened_at failed: %s", err.Error())
		return false, err
	}
	return rows > 0, nil
}

// BackfillSurveyedJourney 存量状态订正(设计 M-2,幂等可重跑):
// 有答卷但状态仍 REGISTERED 的存量受试记录一次性推进 SURVEYED(埋点上线前的历史数据)。
// SystemViewer 上下文执行(跨租户全量);EXISTS 子查询免 JOIN,重复执行 rows=0 无副作用。
func (r *SubjectRepo) BackfillSurveyedJourney(ctx context.Context) (int, error) {
	rows, err := r.entClient.Client().Subject.Update().
		Where(
			subject.JourneyStatusEQ(subject.JourneyStatusRegistered),
			// EXISTS(SELECT 1 FROM sys_dat_subject_answers a WHERE a.subject_id = 本行 id)
			func(s *sql.Selector) {
				answers := sql.Table("sys_dat_subject_answers")
				s.Where(sql.Exists(
					sql.Select().From(answers).
						Where(sql.ColumnsEQ(answers.C("subject_id"), s.C(subject.FieldID))),
				))
			},
		).
		SetJourneyStatus(subject.JourneyStatusSurveyed).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		r.log.Errorf("backfill surveyed journey failed: %s", err.Error())
		return 0, err
	}
	return rows, nil
}
