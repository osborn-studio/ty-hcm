package data

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"golang.org/x/crypto/bcrypt"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/store"
	"go-wind-admin/app/admin/service/internal/data/ent/storestaff"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	storepb "go-wind-admin/api/gen/go/store/service/v1"
)

type StoreStaffRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper          *mapper.CopierMapper[storepb.StoreStaff, ent.StoreStaff]
	statusConverter *mapper.EnumTypeConverter[storepb.StoreStaff_Status, storestaff.Status]

	repository *entCrud.Repository[
		ent.StoreStaffQuery, ent.StoreStaffSelect,
		ent.StoreStaffCreate, ent.StoreStaffCreateBulk,
		ent.StoreStaffUpdate, ent.StoreStaffUpdateOne,
		ent.StoreStaffDelete,
		predicate.StoreStaff,
		storepb.StoreStaff, ent.StoreStaff,
	]
}

func NewStoreStaffRepo(
	ctx *bootstrap.Context,
	entClient *entCrud.EntClient[*ent.Client],
) *StoreStaffRepo {
	repo := &StoreStaffRepo{
		log:       ctx.NewLoggerHelper("store-staff/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[storepb.StoreStaff, ent.StoreStaff](),
		statusConverter: mapper.NewEnumTypeConverter[storepb.StoreStaff_Status, storestaff.Status](
			storepb.StoreStaff_Status_name, storepb.StoreStaff_Status_value),
	}

	repo.init()

	return repo
}

func (r *StoreStaffRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.StoreStaffQuery, ent.StoreStaffSelect,
		ent.StoreStaffCreate, ent.StoreStaffCreateBulk,
		ent.StoreStaffUpdate, ent.StoreStaffUpdateOne,
		ent.StoreStaffDelete,
		predicate.StoreStaff,
		storepb.StoreStaff, ent.StoreStaff,
	](r.mapper)

	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	r.mapper.AppendConverters(r.statusConverter.NewConverterPair())
}

func (r *StoreStaffRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*storepb.ListStoreStaffResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	builder := r.entClient.Client().StoreStaff.Query()

	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return &storepb.ListStoreStaffResponse{Total: 0, Items: nil}, nil
	}

	// 填充门店名称
	r.fillStoreNames(ctx, ret.Items)

	return &storepb.ListStoreStaffResponse{
		Total: ret.Total,
		Items: ret.Items,
	}, nil
}

func (r *StoreStaffRepo) Get(ctx context.Context, req *storepb.GetStoreStaffRequest) (*storepb.StoreStaff, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	builder := r.entClient.Client().StoreStaff.Query()

	var whereCond []func(s *sql.Selector)
	whereCond = append(whereCond, storestaff.IDEQ(req.GetId()))

	dto, err := r.repository.Get(ctx, builder, nil, whereCond...)
	if err != nil {
		return nil, err
	}

	r.fillStoreNames(ctx, []*storepb.StoreStaff{dto})

	return dto, err
}

func (r *StoreStaffRepo) Create(ctx context.Context, req *storepb.CreateStoreStaffRequest) (err error) {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}

	if req.Data.Username == nil || *req.Data.Username == "" {
		return adminV1.ErrorBadRequest("账号不能为空")
	}
	if req.Data.Password == nil || *req.Data.Password == "" {
		return adminV1.ErrorBadRequest("密码不能为空")
	}
	if req.Data.Name == nil || *req.Data.Name == "" {
		return adminV1.ErrorBadRequest("姓名不能为空")
	}
	if req.Data.StoreId == nil || *req.Data.StoreId == 0 {
		return adminV1.ErrorBadRequest("所属门店不能为空")
	}

	var tx *ent.Tx
	tx, err = r.entClient.Client().Tx(ctx)
	if err != nil {
		r.log.Errorf("start transaction failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("start transaction failed")
	}
	defer func() {
		if err != nil {
			if rollbackErr := tx.Rollback(); rollbackErr != nil {
				r.log.Errorf("transaction rollback failed: %s", rollbackErr.Error())
			}
			return
		}
		if commitErr := tx.Commit(); commitErr != nil {
			r.log.Errorf("transaction commit failed: %s", commitErr.Error())
			err = adminV1.ErrorInternalServerError("transaction commit failed")
		}
	}()

	builder := tx.StoreStaff.Create()

	builder.SetUsername(*req.Data.Username)

	hashedPassword, hashErr := hashStaffPassword(*req.Data.Password)
	if hashErr != nil {
		return adminV1.ErrorInternalServerError("密码加密失败")
	}
	builder.SetPassword(hashedPassword)

	builder.SetName(*req.Data.Name)
	builder.SetStoreID(*req.Data.StoreId)

	if req.Data.Phone != nil {
		builder.SetNillablePhone(req.Data.Phone)
	}
	if req.Data.Status != nil {
		builder.SetStatus(storestaff.Status(req.Data.GetStatus().String()))
	}

	builder.SetCreatedAt(time.Now())

	if _, err = builder.Save(ctx); err != nil {
		r.log.Errorf("insert store_staff failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("insert store_staff failed: %s", err.Error())
	}

	return nil
}

func (r *StoreStaffRepo) Update(ctx context.Context, req *storepb.UpdateStoreStaffRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}

	builder := r.entClient.Client().StoreStaff.UpdateOneID(req.GetId())

	if req.Data.Username != nil && *req.Data.Username != "" {
		builder.SetUsername(*req.Data.Username)
	}

	// 密码留空不修改
	if req.Data.Password != nil && *req.Data.Password != "" {
		hashedPassword, hashErr := hashStaffPassword(*req.Data.Password)
		if hashErr != nil {
			return adminV1.ErrorInternalServerError("密码加密失败")
		}
		builder.SetPassword(hashedPassword)
	}

	if req.Data.Name != nil {
		builder.SetName(*req.Data.Name)
	}
	if req.Data.StoreId != nil {
		builder.SetStoreID(*req.Data.StoreId)
	}
	if req.Data.Phone != nil {
		builder.SetNillablePhone(req.Data.Phone)
	}
	if req.Data.Status != nil {
		builder.SetStatus(storestaff.Status(req.Data.GetStatus().String()))
	}

	builder.SetUpdatedAt(time.Now())

	if _, err := builder.Save(ctx); err != nil {
		r.log.Errorf("update store_staff failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("update store_staff failed")
	}

	return nil
}

func (r *StoreStaffRepo) Delete(ctx context.Context, req *storepb.DeleteStoreStaffRequest) error {
	if req == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}

	_, err := r.entClient.Client().StoreStaff.Delete().
		Where(storestaff.IDEQ(req.GetId())).
		Exec(ctx)
	if err != nil {
		r.log.Errorf("delete store_staff failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete store_staff failed")
	}

	return nil
}

// GetByUsername 按用户名查询（active 状态）
func (r *StoreStaffRepo) GetByUsername(ctx context.Context, username string) (*ent.StoreStaff, error) {
	staff, err := r.entClient.Client().StoreStaff.Query().
		Where(
			storestaff.UsernameEQ(username),
			storestaff.StatusEQ(storestaff.StatusACTIVE),
		).
		Only(ctx)
	if err != nil {
		r.log.Errorf("query store_staff by username failed: %s", err.Error())
		return nil, adminV1.ErrorBadRequest("账号不存在或已禁用")
	}

	return staff, nil
}

// ValidateLogin 验证登录（bcrypt 密码校验）
func (r *StoreStaffRepo) ValidateLogin(ctx context.Context, username, password string) (*ent.StoreStaff, error) {
	staff, err := r.GetByUsername(ctx, username)
	if err != nil {
		return nil, err
	}

	if !checkStaffPassword(password, staff.Password) {
		return nil, adminV1.ErrorBadRequest("密码错误")
	}

	return staff, nil
}

// UpdatePassword 修改密码（验证旧密码 + 设新密码 + password_changed=true）
func (r *StoreStaffRepo) UpdatePassword(ctx context.Context, id uint32, oldPassword, newPassword string) error {
	staff, err := r.entClient.Client().StoreStaff.Get(ctx, id)
	if err != nil {
		r.log.Errorf("get store_staff by id failed: %s", err.Error())
		return adminV1.ErrorBadRequest("账号不存在")
	}

	if !checkStaffPassword(oldPassword, staff.Password) {
		return adminV1.ErrorBadRequest("原密码错误")
	}

	hashedPassword, err := hashStaffPassword(newPassword)
	if err != nil {
		r.log.Errorf("hash password failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("密码处理失败")
	}

	_, err = r.entClient.Client().StoreStaff.UpdateOneID(id).
		SetPassword(hashedPassword).
		SetPasswordChanged(true).
		Save(ctx)
	if err != nil {
		r.log.Errorf("update store_staff password failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("修改密码失败")
	}

	return nil
}

// GetByUserID 按 user_id 反查 staff
func (r *StoreStaffRepo) GetByUserID(ctx context.Context, userId uint32) (*ent.StoreStaff, error) {
	staff, err := r.entClient.Client().StoreStaff.Query().
		Where(storestaff.UserIDEQ(userId)).
		Only(ctx)
	if err != nil {
		r.log.Errorf("query store_staff by user_id failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query store_staff by user_id failed")
	}

	return staff, nil
}

// UpdateUserId 回写 user_id（懒创建后关联）
func (r *StoreStaffRepo) UpdateUserId(ctx context.Context, id uint32, userId uint32) error {
	_, err := r.entClient.Client().StoreStaff.UpdateOneID(id).
		SetUserID(userId).
		Save(ctx)
	if err != nil {
		r.log.Errorf("update store_staff user_id failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("update store_staff user_id failed")
	}

	return nil
}

// fillStoreNames 批量查 sto_stores 填充 store_name
func (r *StoreStaffRepo) fillStoreNames(ctx context.Context, items []*storepb.StoreStaff) {
	if len(items) == 0 {
		return
	}

	// 收集所有 store_id
	storeIds := make(map[uint32]bool)
	for _, item := range items {
		if item != nil && item.StoreId != nil && *item.StoreId > 0 {
			storeIds[*item.StoreId] = true
		}
	}
	if len(storeIds) == 0 {
		return
	}

	ids := make([]uint32, 0, len(storeIds))
	for id := range storeIds {
		ids = append(ids, id)
	}

	// 批量查门店名
	stores, err := r.entClient.Client().Store.Query().
		Where(store.IDIn(ids...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query stores for staff failed: %s", err.Error())
		return
	}

	storeNameMap := make(map[uint32]string)
	for _, s := range stores {
		if s.Name != nil {
			storeNameMap[s.ID] = *s.Name
		}
	}

	// 回填 store_name
	for _, item := range items {
		if item != nil && item.StoreId != nil {
			if name, ok := storeNameMap[*item.StoreId]; ok {
				item.StoreName = &name
			}
		}
	}
}

// hashStaffPassword bcrypt 加密密码
func hashStaffPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

// checkStaffPassword bcrypt 校验密码
func checkStaffPassword(password, hashedPassword string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password))
	return err == nil
}
