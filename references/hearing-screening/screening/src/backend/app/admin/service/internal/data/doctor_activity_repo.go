package data

import (
	"context"
	"fmt"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actactivity"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestcomboitem"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestitem"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttesttype"
)

// DoctorActivityRepo 医生端活动相关数据访问
type DoctorActivityRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewDoctorActivityRepo 创建 DoctorActivityRepo 实例
func NewDoctorActivityRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *DoctorActivityRepo {
	return &DoctorActivityRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/doctor-activity"),
	}
}

// ActivityBrief 活动简要信息
type ActivityBrief struct {
	ID          uint32
	Code        string
	Name        string
	StartDate   string
	EndDate     string
	Status      string
	TestComboID uint32
	PlaceName   string
}

// ListActivities 查询医生可参与的活动（按租户+状态过滤）
func (r *DoctorActivityRepo) ListActivities(ctx context.Context, tenantID uint32, statusFilter []string) ([]*ActivityBrief, error) {
	// 构建查询条件
	query := r.entClient.Client().ActActivity.Query().
		Where(actactivity.Or(
			actactivity.TenantID(tenantID),
			actactivity.TenantID(0), // 平台级活动
		)).
		Where(actactivity.DeletedAtIsNil())

	// 状态过滤
	if len(statusFilter) > 0 {
		// 转换 []string 为 []actactivity.Status
		statuses := make([]actactivity.Status, 0, len(statusFilter))
		for _, s := range statusFilter {
			statuses = append(statuses, actactivity.Status(s))
		}
		query = query.Where(actactivity.StatusIn(statuses...))
	}

	// 执行查询
	activities, err := query.
		Order(ent.Desc(actactivity.FieldStartDate)).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询活动列表失败: %v", err)
		return nil, fmt.Errorf("查询活动列表失败: %w", err)
	}

	// 转换为简要信息
	result := make([]*ActivityBrief, 0, len(activities))
	for _, act := range activities {
		// 解引用指针字段
		code := ""
		if act.Code != nil {
			code = *act.Code
		}
		name := ""
		if act.Name != nil {
			name = *act.Name
		}
		placeName := ""
		if act.PlaceName != nil {
			placeName = *act.PlaceName
		}
		testComboID := uint32(0)
		if act.TestComboID != nil {
			testComboID = *act.TestComboID
		}

		brief := &ActivityBrief{
			ID:          uint32(act.ID),
			Code:        code,
			Name:        name,
			StartDate:   act.StartDate.Format("2006-01-02"),
			EndDate:     act.EndDate.Format("2006-01-02"),
			Status:      string(act.Status),
			TestComboID: testComboID,
			PlaceName:   placeName,
		}
		result = append(result, brief)
	}

	return result, nil
}

// TestTypeBrief 检测项目类型简要信息
type TestTypeBrief struct {
	TypeCode string
	TypeName string
}

// GetTestTypesByComboId 根据组合 ID 查询检测项目类型（去重）
func (r *DoctorActivityRepo) GetTestTypesByComboId(ctx context.Context, comboId uint32) ([]*TestTypeBrief, error) {
	// 1. 查询组合条目，获取 test_item_id 列表
	comboItems, err := r.entClient.Client().TstTestComboItem.Query().
		Where(tsttestcomboitem.ComboIDEQ(comboId)).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询组合条目失败: %v", err)
		return nil, fmt.Errorf("查询组合条目失败: %w", err)
	}

	if len(comboItems) == 0 {
		return []*TestTypeBrief{}, nil
	}

	// 2. 提取 test_item_id 列表
	testItemIDs := make([]uint32, 0, len(comboItems))
	for _, item := range comboItems {
		testItemIDs = append(testItemIDs, item.TestItemID)
	}

	// 3. 查询测试项目，获取 test_type_id 列表
	items, err := r.entClient.Client().TstTestItem.Query().
		Where(tsttestitem.IDIn(testItemIDs...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询测试项目失败: %v", err)
		return nil, fmt.Errorf("查询测试项目失败: %w", err)
	}

	// 4. 提取 test_type_id 列表（去重）
	testTypeIDs := make(map[uint32]bool)
	for _, item := range items {
		testTypeIDs[item.TestTypeID] = true
	}

	// 5. 查询测试类型
	testTypes, err := r.entClient.Client().TstTestType.Query().
		Where(tsttesttype.IDIn(func() []uint32 {
			ids := make([]uint32, 0, len(testTypeIDs))
			for id := range testTypeIDs {
				ids = append(ids, id)
			}
			return ids
		}()...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询测试类型失败: %v", err)
		return nil, fmt.Errorf("查询测试类型失败: %w", err)
	}

	// 6. 转换为 TestTypeBrief
	result := make([]*TestTypeBrief, 0, len(testTypes))
	for _, tt := range testTypes {
		result = append(result, &TestTypeBrief{
			TypeCode: tt.Code,
			TypeName: tt.Name,
		})
	}

	return result, nil
}

// BindSubjectToActivity 受试者绑定活动（如果未绑定）
func (r *DoctorActivityRepo) BindSubjectToActivity(ctx context.Context, subjectId, activityId uint32) error {
	// 查询受试者
	subject, err := r.entClient.Client().Subject.Get(ctx, subjectId)
	if err != nil {
		r.log.Errorf("受试者不存在: %v", err)
		return fmt.Errorf("受试者不存在: %w", err)
	}

	// 如果已绑定活动，不覆盖
	if subject.ActivityID != nil && *subject.ActivityID != 0 {
		r.log.Infof("受试者 %d 已绑定活动 %d，跳过绑定", subjectId, *subject.ActivityID)
		return nil
	}

	// 更新受试者活动 ID
	_, err = r.entClient.Client().Subject.UpdateOneID(subjectId).
		SetActivityID(activityId).
		Save(ctx)
	if err != nil {
		r.log.Errorf("绑定受试者到活动失败: %v", err)
		return fmt.Errorf("绑定失败: %w", err)
	}

	r.log.Infof("受试者 %d 成功绑定到活动 %d", subjectId, activityId)
	return nil
}
