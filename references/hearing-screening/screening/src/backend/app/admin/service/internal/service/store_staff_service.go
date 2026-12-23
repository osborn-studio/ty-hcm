package service

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"

	"go-wind-admin/app/admin/service/internal/data"
	entCrud "github.com/tx7do/go-crud/entgo"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	authenticationV1 "go-wind-admin/api/gen/go/authentication/service/v1"
	storeV1 "go-wind-admin/api/gen/go/store/service/v1"
)

type StoreStaffService struct {
	log *log.Helper

	storeStaffRepo  *data.StoreStaffRepo
	storeRepo       *data.StoreRepo
	storeUserService *StoreUserService
	entClient       *entCrud.EntClient[*ent.Client]
	authenticator   *data.Authenticator
}

func NewStoreStaffService(
	ctx *bootstrap.Context,
	storeStaffRepo *data.StoreStaffRepo,
	storeRepo *data.StoreRepo,
	storeUserService *StoreUserService,
	entClient *entCrud.EntClient[*ent.Client],
	authenticator *data.Authenticator,
) *StoreStaffService {
	return &StoreStaffService{
		log:               ctx.NewLoggerHelper("store-staff/service/admin-service"),
		storeStaffRepo:    storeStaffRepo,
		storeRepo:         storeRepo,
		storeUserService:  storeUserService,
		entClient:         entClient,
		authenticator:     authenticator,
	}
}

// ========== CRUD ==========

func (s *StoreStaffService) List(ctx context.Context, req *paginationV1.PagingRequest) (*storeV1.ListStoreStaffResponse, error) {
	return s.storeStaffRepo.List(ctx, req)
}

func (s *StoreStaffService) Get(ctx context.Context, req *storeV1.GetStoreStaffRequest) (*storeV1.StoreStaff, error) {
	return s.storeStaffRepo.Get(ctx, req)
}

func (s *StoreStaffService) Create(ctx context.Context, req *storeV1.CreateStoreStaffRequest) (*emptypb.Empty, error) {
	if req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	req.Data.CreatedBy = trans.Ptr(operator.UserId)

	// 切到系统身份（绕过权限过滤）
	ctx = viewer.NewSystemViewerContext(ctx)

	// 1. 创建 store_staff 记录
	if err = s.storeStaffRepo.Create(ctx, req); err != nil {
		return nil, err
	}

	// 2. 自动创建 sys_user + sys_store_users 绑定（VER 兼容）
	staffName := req.Data.GetName()
	staffUsername := req.Data.GetUsername()
	storeId := req.Data.GetStoreId()

	userID, err := s.createStaffUser(ctx, staffName, staffUsername)
	if err != nil {
		s.log.Errorf("auto-create sys_user for store_staff failed: %v", err)
		// 不阻塞主流程：staff 账号已创建成功，user_id 可后续补建
		return &emptypb.Empty{}, nil
	}

	// 3. 查找刚创建的 staff 记录，回写 user_id
	staff, err := s.storeStaffRepo.GetByUsername(ctx, staffUsername)
	if err != nil {
		s.log.Errorf("find staff after create failed: %v", err)
		return &emptypb.Empty{}, nil
	}
	_ = s.storeStaffRepo.UpdateUserId(ctx, staff.ID, userID)

	// 4. 创建 sys_store_users 绑定（VER GetUserActiveStoreId 需要）
	bindReq := &storeV1.BindStoreUserRequest{
		UserId:  userID,
		StoreId: storeId,
	}
	if _, err = s.storeUserService.Bind(ctx, bindReq); err != nil {
		s.log.Errorf("auto-bind store_user failed: %v", err)
		// 不阻塞主流程
	}

	return &emptypb.Empty{}, nil
}

func (s *StoreStaffService) Update(ctx context.Context, req *storeV1.UpdateStoreStaffRequest) (*emptypb.Empty, error) {
	if req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}

	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)

	if err = s.storeStaffRepo.Update(ctx, req); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *StoreStaffService) Delete(ctx context.Context, req *storeV1.DeleteStoreStaffRequest) (*emptypb.Empty, error) {
	if err := s.storeStaffRepo.Delete(ctx, req); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

// ========== Login ==========

func (s *StoreStaffService) Login(ctx context.Context, req *storeV1.StoreStaffLoginRequest) (*storeV1.StoreStaffLoginResponse, error) {
	if req.GetUsername() == "" {
		return nil, adminV1.ErrorBadRequest("请输入账号")
	}
	if req.GetPassword() == "" {
		return nil, adminV1.ErrorBadRequest("请输入密码")
	}

	// 切到系统身份（绕过权限过滤）
	ctx = viewer.NewSystemViewerContext(ctx)

	// 1. 验证 bcrypt 密码
	staff, err := s.storeStaffRepo.ValidateLogin(ctx, req.GetUsername(), req.GetPassword())
	if err != nil {
		return nil, err
	}

	mustChangePassword := !staff.PasswordChanged

	// 2. 懒创建 sys_user（首次登录）
	var userID uint32
	if staff.UserID != nil && *staff.UserID != 0 {
		userID = *staff.UserID
	} else {
		userID, err = s.createStaffUser(ctx, staff.Name, staff.Username)
		if err != nil {
			return nil, adminV1.ErrorBadRequest("创建用户失败，请联系管理员")
		}
		_ = s.storeStaffRepo.UpdateUserId(ctx, staff.ID, userID)

		// 同步创建 sys_store_users 绑定
		bindReq := &storeV1.BindStoreUserRequest{
			UserId:  userID,
			StoreId: staff.StoreID,
		}
		if _, bindErr := s.storeUserService.Bind(ctx, bindReq); bindErr != nil {
			s.log.Warnf("auto-bind on first login failed: %v", bindErr)
		}
	}

	// 3. 查门店名
	var storeName string
	if storeEntity, storeErr := s.storeRepo.Get(ctx, staff.StoreID); storeErr == nil && storeEntity != nil && storeEntity.Name != nil {
		storeName = *storeEntity.Name
	}

	// 4. 构建 staffInfo
	var phone string
	if staff.Phone != nil {
		phone = *staff.Phone
	}
	staffInfo := &storeV1.StoreStaffInfo{
		Id:        staff.ID,
		Name:      staff.Name,
		Phone:     phone,
		StoreId:   staff.StoreID,
		StoreName: storeName,
	}

	// 5. 创建 JWT token
	tokenPayload := &authenticationV1.UserTokenPayload{
		UserId:   userID,
		Username: trans.Ptr(staff.Name),
		Roles:    []string{"store_staff"},
	}

	accessToken, refreshToken, err := s.authenticator.CreateUserToken(ctx, authenticationV1.ClientType_admin, tokenPayload)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("登录失败，请稍后重试")
	}

	return &storeV1.StoreStaffLoginResponse{
		AccessToken:        accessToken,
		RefreshToken:       refreshToken,
		ExpiresIn:          int64(s.authenticator.GetAccessTokenExpires(authenticationV1.ClientType_admin).Seconds()),
		StaffInfo:          staffInfo,
		MustChangePassword: mustChangePassword,
	}, nil
}

// ========== ChangePassword ==========

func (s *StoreStaffService) ChangePassword(ctx context.Context, req *storeV1.StoreStaffChangePasswordRequest) (*emptypb.Empty, error) {
	if req.GetOldPassword() == "" || req.GetNewPassword() == "" {
		return nil, adminV1.ErrorBadRequest("旧密码和新密码不能为空")
	}

	// 从 JWT context 取当前用户
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}

	// 切到系统身份
	ctx = viewer.NewSystemViewerContext(ctx)

	// 按 user_id 找到 staff 记录
	staff, err := s.storeStaffRepo.GetByUserID(ctx, operator.GetUserId())
	if err != nil {
		return nil, adminV1.ErrorBadRequest("找不到对应的门店员工记录")
	}

	if err = s.storeStaffRepo.UpdatePassword(ctx, staff.ID, req.GetOldPassword(), req.GetNewPassword()); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

// ========== Internal ==========

// createStaffUser 创建系统用户记录（用于 VER 兼容和审计关联）
func (s *StoreStaffService) createStaffUser(ctx context.Context, name string, username string) (uint32, error) {
	client := s.entClient.Client()

	// 生成唯一 username
	sysUsername := fmt.Sprintf("staff_%s", username)
	existingUser, _ := client.User.Query().Where(user.UsernameEQ(sysUsername)).Only(ctx)
	if existingUser != nil {
		return existingUser.ID, nil
	}

	// 追加时间戳保证唯一
	sysUsername = fmt.Sprintf("%s_%d", sysUsername, time.Now().UnixNano()%1000000)

	tx, err := client.Tx(ctx)
	if err != nil {
		return 0, fmt.Errorf("start transaction failed: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	entUser, err := tx.User.Create().
		SetUsername(sysUsername).
		SetNillableNickname(&name).
		SetStatus(user.StatusNormal).
		SetCreatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("create user failed: %w", err)
	}

	if err = tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit failed: %w", err)
	}

	return entUser.ID, nil
}
