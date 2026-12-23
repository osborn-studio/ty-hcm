package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/testresult"
)

// TestResultRepo 检测结果仓储(计划 220945 任务 0003)。
// bespoke 形态:返回 *ent.TestResult,service 层手工组装 proto(对齐 SubjectRepo 惯例);
// 展示值规则(人工优先/G-8 幂等/COMPUTED 守卫)集中在本仓储写入口,决策纯函数见 dat_result_rules.go。
// ⚠️ 系统上下文调用方(回填任务)须自带 SystemViewer ctx 并显式传 tenantID(privacy 不自动注入)。
type TestResultRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewTestResultRepo 构造检测结果仓储。
func NewTestResultRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *TestResultRepo {
	return &TestResultRepo{
		log:       ctx.NewLoggerHelper("dat/test-result/repo"),
		entClient: entClient,
	}
}

// ListBySubject 按受试记录查全部检测结果(检测录入页/详情加载)。
func (r *TestResultRepo) ListBySubject(ctx context.Context, subjectID uint32) ([]*ent.TestResult, error) {
	rows, err := r.entClient.Client().TestResult.Query().
		Where(testresult.SubjectIDEQ(subjectID)).
		Order(ent.Asc(testresult.FieldItemID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("list results by subject failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("list test results failed")
	}
	return rows, nil
}

// MapBySubjectIDs 批量预载多受试记录的结果(DAT-05 列表九分组组装,禁 N+1)。
func (r *TestResultRepo) MapBySubjectIDs(ctx context.Context, subjectIDs []uint32) (map[uint32][]*ent.TestResult, error) {
	// 空入参直接返回空 map(防全表 IN ())
	if len(subjectIDs) == 0 {
		return map[uint32][]*ent.TestResult{}, nil
	}
	rows, err := r.entClient.Client().TestResult.Query().
		Where(testresult.SubjectIDIn(subjectIDs...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("map results by subjects failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("load test results failed")
	}
	// 按受试记录分组
	out := make(map[uint32][]*ent.TestResult, len(subjectIDs))
	for _, row := range rows {
		out[row.SubjectID] = append(out[row.SubjectID], row)
	}
	return out, nil
}

// ListBySubjectInTx 事务内按受试记录查全部结果(完成检测校验用,与绑定行锁同事务防漂移)。
func (r *TestResultRepo) ListBySubjectInTx(ctx context.Context, tx *ent.Tx, subjectID uint32) ([]*ent.TestResult, error) {
	rows, err := tx.TestResult.Query().
		Where(testresult.SubjectIDEQ(subjectID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("list results by subject in tx failed: %s", err.Error())
		return nil, err
	}
	return rows, nil
}

// HasAnyInTx 事务内判定受试记录是否已有任何结果行(SR-3 首条推进判定)。
func (r *TestResultRepo) HasAnyInTx(ctx context.Context, tx *ent.Tx, subjectID uint32) (bool, error) {
	exist, err := tx.TestResult.Query().
		Where(testresult.SubjectIDEQ(subjectID)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("check subject results exist failed: %s", err.Error())
		return false, err
	}
	return exist, nil
}

// ExistsByActivityInTx 事务内判定场次是否已有检测数据(换绑守卫 C-3;须在绑定行 FOR UPDATE 后调用)。
func (r *TestResultRepo) ExistsByActivityInTx(ctx context.Context, tx *ent.Tx, activityCode string) (bool, error) {
	exist, err := tx.TestResult.Query().
		Where(testresult.ActivityCodeEQ(activityCode)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("check activity results exist failed: %s", err.Error())
		return false, err
	}
	return exist, nil
}

// GetBySubjectItemInTx 事务内按 (subject,item) 取结果行(upsert 前置查询;未命中返回 (nil,nil))。
func (r *TestResultRepo) GetBySubjectItemInTx(ctx context.Context, tx *ent.Tx, subjectID, itemID uint32) (*ent.TestResult, error) {
	row, err := tx.TestResult.Query().
		Where(testresult.SubjectIDEQ(subjectID), testresult.ItemIDEQ(itemID)).
		Only(ctx)
	if err != nil {
		// 未命中不是错误(走创建路径)
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("get result by subject+item failed: %s", err.Error())
		return nil, err
	}
	return row, nil
}

// ManualWrite 人工录入/修正/缺测标记的单条目载荷(值与缺测互斥由 service 校验)。
type ManualWrite struct {
	ItemID        uint32                    // 条目 ID
	ItemCode      string                    // 条目编码(冗余锚点)
	ValueNum      *float64                  // 数值(nil=清空)
	ValueStr      *string                   // 字符串值(nil=清空)
	IsMissing     bool                      // 缺测标记
	MissingReason testresult.MissingReason  // 缺测原因(缺测时必填)
	MissingNote   string                    // 缺测备注
}

// SaveManualInTx 人工写入(source=MANUAL):upsert 一条目一行;不触碰 device_* 留痕列。
// 返回是否新建行(SR-3 首条判定辅助)。
func (r *TestResultRepo) SaveManualInTx(
	ctx context.Context, tx *ent.Tx,
	subjectID uint32, activityCode string, tenantID, operator *uint32,
	w ManualWrite,
) (bool, error) {
	// upsert 前置查询(事务内,uix 兜底并发)
	existing, err := r.GetBySubjectItemInTx(ctx, tx, subjectID, w.ItemID)
	if err != nil {
		return false, err
	}
	// 显式时间戳(mixin.TimeAt 无默认值,不设则落 NULL——5d60dbf 血泪教训)
	now := time.Now()
	// 创建路径
	if existing == nil {
		builder := tx.TestResult.Create().
			SetSubjectID(subjectID).
			SetActivityCode(activityCode).
			SetItemID(w.ItemID).
			SetItemCode(w.ItemCode).
			SetSource(testresult.SourceManual).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			SetNillableTenantID(tenantID).
			SetNillableCreatedBy(operator).
			SetNillableUpdatedBy(operator)
		// 缺测与值互斥写入
		if w.IsMissing {
			builder.SetIsMissing(true).
				SetMissingReason(w.MissingReason).
				SetMissingNote(w.MissingNote)
		} else {
			builder.SetNillableValueNum(w.ValueNum).
				SetNillableValueStr(w.ValueStr)
		}
		if err = builder.Exec(ctx); err != nil {
			r.log.Errorf("create manual result failed: %s", err.Error())
			return false, err
		}
		return true, nil
	}
	// 更新路径:人工写入覆盖展示值与缺测态,设备留痕列不动
	upd := tx.TestResult.UpdateOne(existing).
		SetSource(testresult.SourceManual).
		SetUpdatedAt(now).
		SetNillableUpdatedBy(operator)
	if w.IsMissing {
		// 缺测:清值+写原因
		upd.SetIsMissing(true).
			SetMissingReason(w.MissingReason).
			SetMissingNote(w.MissingNote).
			ClearValueNum().
			SetValueStr("")
	} else {
		// 有值/清值:清缺测态
		upd.SetIsMissing(false).
			ClearMissingReason().
			SetMissingNote("")
		if w.ValueNum != nil {
			upd.SetValueNum(*w.ValueNum)
		} else {
			upd.ClearValueNum()
		}
		if w.ValueStr != nil {
			upd.SetValueStr(*w.ValueStr)
		} else {
			upd.SetValueStr("")
		}
	}
	if err = upd.Exec(ctx); err != nil {
		r.log.Errorf("update manual result failed: %s", err.Error())
		return false, err
	}
	return false, nil
}

// SaveComputedInTx 系统计算写入(source=COMPUTED,PTA 专用):value=nil 表示缺频置空(保留行)。
// 不触碰缺测态与设备留痕列;人工/设备写入路径对 COMPUTED 行恒拒写(决策函数守卫)。
func (r *TestResultRepo) SaveComputedInTx(
	ctx context.Context, tx *ent.Tx,
	subjectID uint32, activityCode string, tenantID, operator *uint32,
	itemID uint32, itemCode string, value *float64,
) error {
	existing, err := r.GetBySubjectItemInTx(ctx, tx, subjectID, itemID)
	if err != nil {
		return err
	}
	// 显式时间戳(TimeAt 无默认值)
	now := time.Now()
	// 创建路径(首次计算)
	if existing == nil {
		builder := tx.TestResult.Create().
			SetSubjectID(subjectID).
			SetActivityCode(activityCode).
			SetItemID(itemID).
			SetItemCode(itemCode).
			SetSource(testresult.SourceComputed).
			SetNillableValueNum(value).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			SetNillableTenantID(tenantID).
			SetNillableCreatedBy(operator).
			SetNillableUpdatedBy(operator)
		if err = builder.Exec(ctx); err != nil {
			r.log.Errorf("create computed result failed: %s", err.Error())
			return err
		}
		return nil
	}
	// 更新路径:重算覆盖(nil→清空)
	upd := tx.TestResult.UpdateOne(existing).
		SetSource(testresult.SourceComputed).
		SetUpdatedAt(now).
		SetNillableUpdatedBy(operator)
	if value != nil {
		upd.SetValueNum(*value)
	} else {
		upd.ClearValueNum()
	}
	if err = upd.Exec(ctx); err != nil {
		r.log.Errorf("update computed result failed: %s", err.Error())
		return err
	}
	return nil
}

// DeviceWrite 设备回填的单条目载荷(G-8 幂等键=MeasuredAt)。
type DeviceWrite struct {
	ItemID     uint32    // 条目 ID
	ItemCode   string    // 条目编码
	ValueNum   *float64  // 数值型值(与 ValueStr 二选一)
	ValueStr   *string   // 字符串值
	MeasuredAt time.Time // 设备测量时间(G-8 比较键)
	FileID     uint32    // 来源文件 ID(留痕)
}

// SaveDeviceInTx 设备回填写入:按 DecideDeviceApply 决策执行(G-8/人工优先/缺测清除/COMPUTED 守卫)。
// 返回 (是否新建行, 是否发生任何写入)。
func (r *TestResultRepo) SaveDeviceInTx(
	ctx context.Context, tx *ent.Tx,
	subjectID uint32, activityCode string, tenantID, operator *uint32,
	w DeviceWrite,
) (created bool, applied bool, err error) {
	existing, err := r.GetBySubjectItemInTx(ctx, tx, subjectID, w.ItemID)
	if err != nil {
		return false, false, err
	}
	// 显式时间戳(TimeAt 无默认值)
	now := time.Now()
	// 创建路径:展示值+设备留痕全写
	if existing == nil {
		builder := tx.TestResult.Create().
			SetSubjectID(subjectID).
			SetActivityCode(activityCode).
			SetItemID(w.ItemID).
			SetItemCode(w.ItemCode).
			SetSource(testresult.SourceDevice).
			SetNillableValueNum(w.ValueNum).
			SetNillableValueStr(w.ValueStr).
			SetNillableDeviceValueNum(w.ValueNum).
			SetNillableDeviceValueStr(w.ValueStr).
			SetDeviceMeasuredAt(w.MeasuredAt).
			SetDeviceFileID(w.FileID).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			SetNillableTenantID(tenantID).
			SetNillableCreatedBy(operator).
			SetNillableUpdatedBy(operator)
		if err = builder.Exec(ctx); err != nil {
			r.log.Errorf("create device result failed: %s", err.Error())
			return false, false, err
		}
		return true, true, nil
	}
	// 既有行:按决策执行
	d := DecideDeviceApply(existing, w.MeasuredAt)
	if !d.WriteDisplay && !d.WriteDeviceCols {
		// G-8 跳过/COMPUTED 守卫
		return false, false, nil
	}
	upd := tx.TestResult.UpdateOne(existing).
		SetUpdatedAt(now).
		SetNillableUpdatedBy(operator)
	// 设备留痕三列
	if d.WriteDeviceCols {
		upd.SetNillableDeviceValueNum(w.ValueNum).
			SetNillableDeviceValueStr(w.ValueStr).
			SetDeviceMeasuredAt(w.MeasuredAt).
			SetDeviceFileID(w.FileID)
	}
	// 展示值(source→DEVICE)
	if d.WriteDisplay {
		upd.SetSource(testresult.SourceDevice)
		if w.ValueNum != nil {
			upd.SetValueNum(*w.ValueNum)
		} else {
			upd.ClearValueNum()
		}
		if w.ValueStr != nil {
			upd.SetValueStr(*w.ValueStr)
		} else {
			upd.SetValueStr("")
		}
	}
	// 设备有数据即非缺测
	if d.ClearMissing {
		upd.SetIsMissing(false).
			ClearMissingReason().
			SetMissingNote("")
	}
	if err = upd.Exec(ctx); err != nil {
		r.log.Errorf("update device result failed: %s", err.Error())
		return false, false, err
	}
	return false, true, nil
}
