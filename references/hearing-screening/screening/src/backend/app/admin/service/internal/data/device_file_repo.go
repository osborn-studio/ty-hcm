package data

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"github.com/jinzhu/copier"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/go-utils/trans"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/devicefile"
	"go-wind-admin/app/admin/service/internal/data/ent/devicefileaction"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/subject"
	"go-wind-admin/pkg/otoxml"
)

// DeviceFileActionDraft 解析产出的单个 Action 落库草稿
type DeviceFileActionDraft struct {
	DataType        string // ActionId 的 DataType
	FormatNamespace string // Public 根元素命名空间
	Category        string // 命名空间归类
	Description     string // 测量描述
	ActionTime      string // 测量时间原文
	ParsedJSON      string // 解析结果 JSON
}

// DeviceFileRepo 设备文件数据仓储 / Device file repository
type DeviceFileRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper       *mapper.CopierMapper[screeningV1.DeviceFile, ent.DeviceFile]
	actionMapper *mapper.CopierMapper[screeningV1.DeviceFileAction, ent.DeviceFileAction]
	repository   *entCrud.Repository[
		ent.DeviceFileQuery, ent.DeviceFileSelect,
		ent.DeviceFileCreate, ent.DeviceFileCreateBulk,
		ent.DeviceFileUpdate, ent.DeviceFileUpdateOne,
		ent.DeviceFileDelete,
		predicate.DeviceFile,
		screeningV1.DeviceFile, ent.DeviceFile,
	]
}

// NewDeviceFileRepo 创建设备文件仓储
func NewDeviceFileRepo(
	ctx *bootstrap.Context,
	entClient *entCrud.EntClient[*ent.Client],
) *DeviceFileRepo {
	r := &DeviceFileRepo{
		entClient:    entClient,
		log:          ctx.NewLoggerHelper("repo/device-file"),
		mapper:       mapper.NewCopierMapper[screeningV1.DeviceFile, ent.DeviceFile](),
		actionMapper: mapper.NewCopierMapper[screeningV1.DeviceFileAction, ent.DeviceFileAction](),
	}

	r.repository = entCrud.NewRepository[
		ent.DeviceFileQuery, ent.DeviceFileSelect,
		ent.DeviceFileCreate, ent.DeviceFileCreateBulk,
		ent.DeviceFileUpdate, ent.DeviceFileUpdateOne,
		ent.DeviceFileDelete,
		predicate.DeviceFile,
		screeningV1.DeviceFile, ent.DeviceFile,
	](r.mapper)

	// 注册时间类型转换器（必须）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	r.actionMapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.actionMapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 值类型 time.Time → *string 组合补缺：库内 TimeStringConverterPair 只注册指针对，
	// 本表 file_modified_at 为非 Nillable 值类型字段，缺此组合会被 copier 丢弃、DTO 恒空串
	//（与 RR-MAP-01 枚举 value/ptr 组合缺陷同类，修复思路参照 enumConverterPairs）
	r.mapper.AppendConverters([]copier.TypeConverter{{
		SrcType: time.Time{},
		DstType: trans.Ptr(""),
		Fn: func(src any) (any, error) {
			t := src.(time.Time)
			// 零值时间视为未上报，输出空串而非 0001-01-01
			if t.IsZero() {
				return trans.Ptr(""), nil
			}
			return copierutil.TimeToString(&t), nil
		},
	}})

	return r
}

// List 分页查询设备文件
func (r *DeviceFileRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListDeviceFileResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().DeviceFile.Query()
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return &screeningV1.ListDeviceFileResponse{Total: 0, Items: nil}, nil
	}
	return &screeningV1.ListDeviceFileResponse{Total: ret.Total, Items: ret.Items}, nil
}

// Get 查询设备文件详情
func (r *DeviceFileRepo) Get(ctx context.Context, req *screeningV1.GetDeviceFileRequest) (*screeningV1.DeviceFile, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().DeviceFile.Query()
	// 按查询条件组装 where
	var whereCond []func(s *sql.Selector)
	switch req.QueryBy.(type) {
	default:
	case *screeningV1.GetDeviceFileRequest_Id:
		whereCond = append(whereCond, devicefile.IDEQ(req.GetId()))
	}
	return r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
}

// GetByHash 按内容哈希查文件（上传去重），未命中返回 nil, nil
func (r *DeviceFileRepo) GetByHash(ctx context.Context, hash string) (*ent.DeviceFile, error) {
	f, err := r.entClient.Client().DeviceFile.Query().
		Where(devicefile.FileHashEQ(hash)).
		Only(ctx)
	// 未命中不是错误，返回 nil,nil 供调用方走新建分支
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		r.log.Errorf("query device file by hash failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query device file by hash failed")
	}
	return f, nil
}

// GetEnt 按 ID 查 Ent 实体（解析任务用）
func (r *DeviceFileRepo) GetEnt(ctx context.Context, id uint32) (*ent.DeviceFile, error) {
	f, err := r.entClient.Client().DeviceFile.Get(ctx, id)
	if err != nil {
		r.log.Errorf("get device file failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("get device file failed")
	}
	return f, nil
}

// ListIDsBySubjectRecords 按受试记录 ID 集取已关联文件 ID(DAT 绑定即补回填圈选;计划 220945 附加读方法)。
func (r *DeviceFileRepo) ListIDsBySubjectRecords(ctx context.Context, subjectRecordIDs []uint32) ([]uint32, error) {
	// 空入参防全表
	if len(subjectRecordIDs) == 0 {
		return nil, nil
	}
	ids, err := r.entClient.Client().DeviceFile.Query().
		Where(devicefile.SubjectRecordIDIn(subjectRecordIDs...)).
		IDs(ctx)
	if err != nil {
		r.log.Errorf("list device file ids by subjects failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query device files failed")
	}
	return ids, nil
}

// ListBySubjectRecord 按受试记录取全部已关联文件实体(RPT 报告 XML 数据详情分节;计划 805779 附加读方法)。
// 计划 526096:排序改为 id 升序——报告按采集先后顺序成节,与 XML 检索页解析结果的时间顺序一致(AC-19)。
func (r *DeviceFileRepo) ListBySubjectRecord(ctx context.Context, subjectRecordID uint32) ([]*ent.DeviceFile, error) {
	// 0 值防误查未关联池
	if subjectRecordID == 0 {
		return nil, nil
	}
	rows, err := r.entClient.Client().DeviceFile.Query().
		Where(devicefile.SubjectRecordIDEQ(subjectRecordID)).
		Order(ent.Asc(devicefile.FieldID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("list device files by subject failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query device files failed")
	}
	return rows, nil
}

// MapCountBySubjectRecords 按受试记录批量统计已关联文件数(DAT 列表行数据装配;计划 555193 附加读方法)。
func (r *DeviceFileRepo) MapCountBySubjectRecords(ctx context.Context, subjectRecordIDs []uint32) (map[uint32]uint32, error) {
	// 空入参防全表
	if len(subjectRecordIDs) == 0 {
		return map[uint32]uint32{}, nil
	}
	var rows []struct {
		SubjectRecordID uint32 `json:"subject_record_id"`
		Count           uint32 `json:"count"`
	}
	// GROUP BY 一次聚合(禁循环逐条查库)
	err := r.entClient.Client().DeviceFile.Query().
		Where(devicefile.SubjectRecordIDIn(subjectRecordIDs...)).
		GroupBy(devicefile.FieldSubjectRecordID).
		Aggregate(ent.Count()).
		Scan(ctx, &rows)
	if err != nil {
		r.log.Errorf("count device files by subjects failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query device files failed")
	}
	out := make(map[uint32]uint32, len(rows))
	for _, row := range rows {
		out[row.SubjectRecordID] = row.Count
	}
	return out, nil
}

// CreateReceived 新建"已接收"状态的文件记录，返回自增 ID
func (r *DeviceFileRepo) CreateReceived(
	ctx context.Context,
	fileName, fileHash, deviceName, bucket, key string,
	size uint64, modifiedAt time.Time,
) (uint32, error) {
	f, err := r.entClient.Client().DeviceFile.Create().
		SetFileName(fileName).
		SetFileHash(fileHash).
		SetFileSize(size).
		SetDeviceName(deviceName).
		SetFileModifiedAt(modifiedAt).
		SetStorageBucket(bucket).
		SetStorageKey(key).
		SetStatus("received").
		SetCreatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		r.log.Errorf("insert device file failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("insert device file failed")
	}
	return f.ID, nil
}

// MarkParseFailed 标记解析失败并记录原因
func (r *DeviceFileRepo) MarkParseFailed(ctx context.Context, id uint32, reason string) error {
	err := r.entClient.Client().DeviceFile.UpdateOneID(id).
		SetStatus("parse_failed").
		SetParseError(reason).
		SetUpdatedAt(time.Now()).
		Exec(ctx)
	if err != nil {
		r.log.Errorf("mark device file parse failed error: %s", err.Error())
		return adminV1.ErrorInternalServerError("mark device file parse failed error")
	}
	return nil
}

// ResetToReceived 重解析前回置为已接收并清空失败原因（PRD §5.10.1："解析失败 → 已接收：重新解析"）
func (r *DeviceFileRepo) ResetToReceived(ctx context.Context, id uint32) error {
	err := r.entClient.Client().DeviceFile.UpdateOneID(id).
		SetStatus("received").
		SetParseError("").
		SetUpdatedAt(time.Now()).
		Exec(ctx)
	if err != nil {
		r.log.Errorf("reset device file to received failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("reset device file to received failed")
	}
	return nil
}

// UpdateParsed 解析成功后回写患者信息、命名空间与状态。
// 行锁事务内以 DB 最新行裁决关联：解析进行期间发生的手动关联不被覆盖
// （DEV-04"重新解析不丢失已有关联"在并发下依然成立，设计文档 §3.2/DD-08）。
func (r *DeviceFileRepo) UpdateParsed(
	ctx context.Context, id uint32,
	c otoxml.Client, namespaces string,
	status string, subjectRecordID uint32,
) error {
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		return adminV1.ErrorInternalServerError("open transaction failed")
	}
	// 行锁读最新行：已有关联（自动或解析期间的手动关联）一律保留，状态强制已关联
	row, err := tx.DeviceFile.Query().
		Where(devicefile.IDEQ(id)).
		ForUpdate().
		Only(ctx)
	if err != nil {
		_ = tx.Rollback()
		r.log.Errorf("lock device file for update parsed failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("lock device file for update parsed failed")
	}
	if row.SubjectRecordID != 0 {
		subjectRecordID = row.SubjectRecordID
		status = "associated"
	}
	// 回写患者信息与解析终态
	if err = tx.DeviceFile.UpdateOneID(id).
		SetPatientClientID(c.ID).
		SetPatientName(c.LastName + c.FirstName).
		SetPatientBirthDate(c.BirthDate).
		SetPatientGender(c.Gender).
		SetSessionNamespaces(namespaces).
		SetStatus(status).
		SetParseError("").
		SetSubjectRecordID(subjectRecordID).
		SetUpdatedAt(time.Now()).
		Exec(ctx); err != nil {
		_ = tx.Rollback()
		r.log.Errorf("update device file parsed failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("update device file parsed failed")
	}
	if err = tx.Commit(); err != nil {
		return adminV1.ErrorInternalServerError("commit transaction failed")
	}
	return nil
}

// GetSubjectTenantID 取受试记录（sys_dat_subjects）的租户ID与存在性（手动关联归属校验用，P1-5）。
// 设备文件为平台级资源无租户上下文，故以 SystemViewer 全局读取目标受试记录租户，交由 service 层比对操作人租户，
// 防跨租户关联构成写入通道（会以受害租户身份落检测结果、推进其旅程）。tenant_id 可空列 nil 视为 0。
func (r *DeviceFileRepo) GetSubjectTenantID(ctx context.Context, subjectRecordID uint32) (uint32, bool, error) {
	row, err := r.entClient.Client().Subject.Query().
		Where(subject.IDEQ(subjectRecordID)).
		Only(ctx)
	if err != nil {
		// 未命中不算错误：交 service 层按"不存在"文案处置
		if ent.IsNotFound(err) {
			return 0, false, nil
		}
		r.log.Errorf("check subject record tenant failed: %s", err.Error())
		return 0, false, adminV1.ErrorInternalServerError("check subject record exist failed")
	}
	// tenant_id 为可空列（平台数据可能为 nil），nil 视为 0
	if row.TenantID == nil {
		return 0, true, nil
	}
	return *row.TenantID, true, nil
}

// SetAssociation 手动关联到受试记录
func (r *DeviceFileRepo) SetAssociation(ctx context.Context, id, subjectRecordID uint32) error {
	err := r.entClient.Client().DeviceFile.UpdateOneID(id).
		SetSubjectRecordID(subjectRecordID).
		SetStatus("associated").
		SetUpdatedAt(time.Now()).
		Exec(ctx)
	if err != nil {
		r.log.Errorf("associate device file failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("associate device file failed")
	}
	return nil
}

// ReplaceActions 事务内替换文件的全部解析结果（重解析幂等）。
// 首步行锁串行化同一文件的并发解析（上传投递与手动重解析的任务可能同时在跑），
// 防止"删-删-插-插"交错残留双份解析结果（设计文档 §3.2/DD-08）。
func (r *DeviceFileRepo) ReplaceActions(ctx context.Context, fileID uint32, drafts []DeviceFileActionDraft) error {
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		return adminV1.ErrorInternalServerError("open transaction failed")
	}
	// 行锁：同文件解析事务在此串行
	if _, err = tx.DeviceFile.Query().
		Where(devicefile.IDEQ(fileID)).
		ForUpdate().
		Only(ctx); err != nil {
		_ = tx.Rollback()
		r.log.Errorf("lock device file for replace actions failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("lock device file for replace actions failed")
	}
	// 删除旧解析结果
	if _, err = tx.DeviceFileAction.Delete().
		Where(devicefileaction.DeviceFileIDEQ(fileID)).
		Exec(ctx); err != nil {
		_ = tx.Rollback()
		r.log.Errorf("delete old device file actions failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete old device file actions failed")
	}
	// 批量插入新解析结果
	if len(drafts) > 0 {
		bulk := make([]*ent.DeviceFileActionCreate, 0, len(drafts))
		now := time.Now()
		for _, d := range drafts {
			bulk = append(bulk, tx.DeviceFileAction.Create().
				SetDeviceFileID(fileID).
				SetDataType(d.DataType).
				SetFormatNamespace(d.FormatNamespace).
				SetCategory(d.Category).
				SetDescription(d.Description).
				SetActionTime(d.ActionTime).
				SetParsedJSON(d.ParsedJSON).
				SetCreatedAt(now))
		}
		if _, err = tx.DeviceFileAction.CreateBulk(bulk...).Save(ctx); err != nil {
			_ = tx.Rollback()
			r.log.Errorf("bulk insert device file actions failed: %s", err.Error())
			return adminV1.ErrorInternalServerError("bulk insert device file actions failed")
		}
	}
	if err = tx.Commit(); err != nil {
		return adminV1.ErrorInternalServerError("commit transaction failed")
	}
	return nil
}

// ListActionsByFileIDs 按文件 ID 集批量取解析结果并按文件分组（RPT XML 明细装配，计划 526096 附加读方法）。
// 返回 map[deviceFileID][]action，组内按 id 升序 = 文件内 Action 原顺序；禁循环逐文件查询（GLOBAL 红线）。
func (r *DeviceFileRepo) ListActionsByFileIDs(ctx context.Context, fileIDs []uint32) (map[uint32][]*ent.DeviceFileAction, error) {
	// 空入参防全表扫描
	if len(fileIDs) == 0 {
		return map[uint32][]*ent.DeviceFileAction{}, nil
	}
	// 单次查询取全，排序保证组内 Action 原顺序
	rows, err := r.entClient.Client().DeviceFileAction.Query().
		Where(devicefileaction.DeviceFileIDIn(fileIDs...)).
		Order(ent.Asc(devicefileaction.FieldID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("list device file actions by file ids failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("list device file actions failed")
	}
	return groupActionsByFileID(rows), nil
}

// groupActionsByFileID 解析结果按所属文件分组（纯内存折叠，保持查询序）。
func groupActionsByFileID(rows []*ent.DeviceFileAction) map[uint32][]*ent.DeviceFileAction {
	grouped := make(map[uint32][]*ent.DeviceFileAction, len(rows))
	for _, row := range rows {
		grouped[row.DeviceFileID] = append(grouped[row.DeviceFileID], row)
	}
	return grouped
}

// ListActions 查询文件的全部解析结果（按 id 升序 = 文件内 Action 顺序）
func (r *DeviceFileRepo) ListActions(ctx context.Context, fileID uint32) (*screeningV1.ListDeviceFileActionResponse, error) {
	rows, err := r.entClient.Client().DeviceFileAction.Query().
		Where(devicefileaction.DeviceFileIDEQ(fileID)).
		Order(ent.Asc(devicefileaction.FieldID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("list device file actions failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("list device file actions failed")
	}
	// 实体 → DTO 逐行映射
	items := make([]*screeningV1.DeviceFileAction, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.actionMapper.ToDTO(row))
	}
	return &screeningV1.ListDeviceFileActionResponse{Items: items, Total: uint64(len(items))}, nil
}
