package mobile

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	authenticationV1 "go-wind-admin/api/gen/go/authentication/service/v1"
	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/data/ent/wechatminibinding"
	"go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/jwt"
)

// MobileWechatAuthService 微信小程序认证服务
type MobileWechatAuthService struct {
	log           *log.Helper
	wechatClient  *data.WechatMiniClient
	entClient     *entgo.EntClient[*ent.Client]
	authenticator *data.Authenticator
}

// NewMobileWechatAuthService 创建微信小程序认证服务
func NewMobileWechatAuthService(
	ctx *bootstrap.Context,
	wechatClient *data.WechatMiniClient,
	entClient *entgo.EntClient[*ent.Client],
	authenticator *data.Authenticator,
) *MobileWechatAuthService {
	return &MobileWechatAuthService{
		log:           ctx.NewLoggerHelper("wechat-auth/service/mobile-service"),
		wechatClient:  wechatClient,
		entClient:     entClient,
		authenticator: authenticator,
	}
}

// WechatLogin 微信小程序一键登录（code2Session + 手机号一键获取）
func (s *MobileWechatAuthService) WechatLogin(ctx context.Context, req *mobileV1.WechatLoginRequest) (*mobileV1.MobileLoginResponse, error) {
	s.log.WithContext(ctx).Infof("WechatLogin: code=%s, phone_code=%s", req.GetCode(), req.GetPhoneCode())

	if req.GetCode() == "" {
		return nil, mobileV1.ErrorBadRequest("code is required")
	}

	ctx = viewer.NewSystemViewerContext(ctx)

	// 1. 调用微信 code2Session 获取 openid
	session, err := s.wechatClient.Code2Session(req.GetCode())
	if err != nil {
		s.log.Errorf("Code2Session failed: %v", err)
		return nil, mobileV1.ErrorBadRequest("微信登录失败: %v", err)
	}

	s.log.Infof("WechatLogin: openid=%s", session.OpenID)

	// 2. 检查是否已有微信账号关联
	existingWxCred, _ := s.entClient.Client().UserCredential.Query().
		Where(
			usercredential.ProviderEQ("wechat_miniprogram"),
			usercredential.ProviderAccountIDEQ(session.OpenID),
		).
		Only(ctx)

	if existingWxCred != nil && existingWxCred.UserID != nil {
		userID := *existingWxCred.UserID
		s.log.WithContext(ctx).Infof("WechatLogin: found existing wx credential, userID=%d", userID)
		s.upsertWechatMiniBinding(ctx, userID, session.OpenID)
		return s.createTokenResponse(ctx, userID)
	}

	// 3. 未注册用户：需要手机号
	if req.GetPhoneCode() == "" {
		return nil, mobileV1.ErrorBadRequest("需要手机号授权，请使用手机号一键登录")
	}

	// 4. 获取手机号
	mobile, err := s.wechatClient.GetPhoneNumberByCode(req.GetPhoneCode())
	if err != nil {
		s.log.Errorf("GetPhoneNumberByCode failed: %v", err)
		return nil, mobileV1.ErrorBadRequest("获取手机号失败: %v", err)
	}

	s.log.Infof("WechatLogin: mobile=%s", mobile)

	return s.loginOrCreateByPhone(ctx, session.OpenID, mobile)
}

// WechatLoginManual 微信小程序手动输入手机号登录（getPhoneNumber 未开通时使用）
func (s *MobileWechatAuthService) WechatLoginManual(ctx context.Context, req *mobileV1.WechatLoginManualRequest) (*mobileV1.MobileLoginResponse, error) {
	s.log.WithContext(ctx).Infof("WechatLoginManual: code=%s, phone=%s", req.GetCode(), req.GetPhone())

	if req.GetCode() == "" {
		return nil, mobileV1.ErrorBadRequest("code is required")
	}
	if req.GetPhone() == "" {
		return nil, mobileV1.ErrorBadRequest("phone is required")
	}

	ctx = viewer.NewSystemViewerContext(ctx)

	// 1. 调用微信 code2Session 获取 openid
	session, err := s.wechatClient.Code2Session(req.GetCode())
	if err != nil {
		s.log.Errorf("Code2Session failed: %v", err)
		return nil, mobileV1.ErrorBadRequest("微信登录失败: %v", err)
	}

	s.log.Infof("WechatLoginManual: openid=%s", session.OpenID)

	// 2. 检查是否已有微信账号关联
	existingWxCred, _ := s.entClient.Client().UserCredential.Query().
		Where(
			usercredential.ProviderEQ("wechat_miniprogram"),
			usercredential.ProviderAccountIDEQ(session.OpenID),
		).
		Only(ctx)

	if existingWxCred != nil && existingWxCred.UserID != nil {
		userID := *existingWxCred.UserID
		s.log.WithContext(ctx).Infof("WechatLoginManual: found existing wx credential, userID=%d", userID)
		s.upsertWechatMiniBinding(ctx, userID, session.OpenID)
		return s.createTokenResponse(ctx, userID)
	}

	// 3. 用手动输入的手机号登录/创建
	return s.loginOrCreateByPhone(ctx, session.OpenID, req.GetPhone())
}

// loginOrCreateByPhone 根据手机号查找或创建用户，并关联微信 openid
func (s *MobileWechatAuthService) loginOrCreateByPhone(ctx context.Context, openID string, mobile string) (*mobileV1.MobileLoginResponse, error) {
	s.log.WithContext(ctx).Infof("loginOrCreateByPhone: openID=%s, mobile=%s", openID, mobile)

	// 1. 检查手机号是否已关联（UserCredential 表）
	existingPhoneCred, err := s.entClient.Client().UserCredential.Query().
		Where(
			usercredential.IdentityTypeEQ(usercredential.IdentityTypePhone),
			usercredential.IdentifierEQ(mobile),
		).
		Only(ctx)
	if err != nil {
		s.log.WithContext(ctx).Infof("loginOrCreateByPhone: no existing phone credential found: %v", err)
	}

	var userID uint32
	now := time.Now()

	if existingPhoneCred != nil && existingPhoneCred.UserID != nil {
		// 手机号已关联，复用该用户，新增微信 credential
		userID = *existingPhoneCred.UserID
		s.log.WithContext(ctx).Infof("loginOrCreateByPhone: found existing phone credential, userID=%d", userID)

		if createErr := s.entClient.Client().UserCredential.Create().
			SetUserID(userID).
			SetIdentityType(usercredential.IdentityTypeSocialOauth).
			SetIdentifier("wechat_" + openID).
			SetCredentialType(usercredential.CredentialTypeCustom).
			SetProvider("wechat_miniprogram").
			SetProviderAccountID(openID).
			SetStatus(usercredential.StatusEnabled).
			SetCreatedAt(now).
			Exec(ctx); createErr != nil {
			s.log.WithContext(ctx).Warnf("loginOrCreateByPhone: create wechat credential failed (may already exist): %v", createErr)
		}
	} else {
		// 1b. PHONE credential not found — fallback: check User.mobile field
		existingUser, err := s.entClient.Client().User.Query().
			Where(user.MobileEQ(mobile)).
			Only(ctx)
		if err != nil {
			s.log.WithContext(ctx).Infof("loginOrCreateByPhone: no existing user by mobile field: %v", err)
		}
		if existingUser != nil {
			userID = existingUser.ID
			s.log.WithContext(ctx).Infof("loginOrCreateByPhone: found legacy user %d by mobile field", userID)

			if createErr := s.entClient.Client().UserCredential.Create().
				SetUserID(userID).
				SetIdentityType(usercredential.IdentityTypePhone).
				SetIdentifier(mobile).
				SetCredentialType(usercredential.CredentialTypeCustom).
				SetProvider("wechat_miniprogram").
				SetProviderAccountID(mobile).
				SetStatus(usercredential.StatusEnabled).
				SetCreatedAt(now).
				Exec(ctx); createErr != nil {
				s.log.WithContext(ctx).Warnf("loginOrCreateByPhone: create phone credential for legacy user failed: %v", createErr)
			}

			if createErr := s.entClient.Client().UserCredential.Create().
				SetUserID(userID).
				SetIdentityType(usercredential.IdentityTypeSocialOauth).
				SetIdentifier("wechat_" + openID).
				SetCredentialType(usercredential.CredentialTypeCustom).
				SetProvider("wechat_miniprogram").
				SetProviderAccountID(openID).
				SetStatus(usercredential.StatusEnabled).
				SetCreatedAt(now).
				Exec(ctx); createErr != nil {
				s.log.WithContext(ctx).Warnf("loginOrCreateByPhone: create wechat credential for legacy user failed: %v", createErr)
			}
		}
	}

	if userID == 0 {
		// 2. 手机号完全未关联，创建新用户
		s.log.WithContext(ctx).Infof("loginOrCreateByPhone: creating new user for mobile=%s", mobile)
		username := fmt.Sprintf("wechat_%s", mobile)

		_, checkErr := s.entClient.Client().User.Query().Where(user.UsernameEQ(username)).Only(ctx)
		if checkErr == nil {
			username = fmt.Sprintf("%s_%d", username, time.Now().UnixNano()%10000)
		}

		tx, txErr := s.entClient.Client().Tx(ctx)
		if txErr != nil {
			return nil, mobileV1.ErrorBadRequest("创建事务失败: %v", txErr)
		}

		entUser, createErr := tx.User.Create().
			SetUsername(username).
			SetNillableMobile(&mobile).
			SetStatus(user.StatusNormal).
			SetCreatedAt(now).
			Save(ctx)
		if createErr != nil {
			_ = tx.Rollback()
			return nil, mobileV1.ErrorBadRequest("创建用户失败: %v", createErr)
		}
		userID = entUser.ID
		s.log.WithContext(ctx).Infof("loginOrCreateByPhone: new user created, id=%d, username=%s", userID, username)

		if createErr = tx.UserCredential.Create().
			SetUserID(userID).
			SetIdentityType(usercredential.IdentityTypeSocialOauth).
			SetIdentifier("wechat_" + openID).
			SetCredentialType(usercredential.CredentialTypeCustom).
			SetProvider("wechat_miniprogram").
			SetProviderAccountID(openID).
			SetStatus(usercredential.StatusEnabled).
			SetCreatedAt(now).
			Exec(ctx); createErr != nil {
			_ = tx.Rollback()
			return nil, mobileV1.ErrorBadRequest("创建微信凭证失败: %v", createErr)
		}

		if createErr = tx.UserCredential.Create().
			SetUserID(userID).
			SetIdentityType(usercredential.IdentityTypePhone).
			SetIdentifier(mobile).
			SetCredentialType(usercredential.CredentialTypeCustom).
			SetProvider("wechat_miniprogram").
			SetProviderAccountID(mobile).
			SetStatus(usercredential.StatusEnabled).
			SetCreatedAt(now).
			Exec(ctx); createErr != nil {
			_ = tx.Rollback()
			return nil, mobileV1.ErrorBadRequest("创建手机号凭证失败: %v", createErr)
		}

		if commitErr := tx.Commit(); commitErr != nil {
			return nil, mobileV1.ErrorBadRequest("提交事务失败: %v", commitErr)
		}
		s.log.WithContext(ctx).Infof("loginOrCreateByPhone: transaction committed for userID=%d", userID)
	}

	// 保存/更新 WechatMiniBinding
	s.upsertWechatMiniBinding(ctx, userID, openID)

	return s.createTokenResponse(ctx, userID)
}

// RefreshToken 刷新令牌
func (s *MobileWechatAuthService) RefreshToken(ctx context.Context, req *mobileV1.MobileRefreshTokenRequest) (*mobileV1.MobileLoginResponse, error) {
	if req.GetRefreshToken() == "" {
		return nil, mobileV1.ErrorBadRequest("refresh_token is required")
	}
	if req.GetAccessToken() == "" {
		return nil, mobileV1.ErrorBadRequest("access_token is required")
	}

	userId, username, err := jwt.ParseUserIdFromExpiredToken(req.GetAccessToken())
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("invalid access token")
	}

	jti, err := s.authenticator.FindRefreshTokenJti(ctx, authenticationV1.ClientType_app, userId, req.GetRefreshToken())
	if err != nil || jti == "" {
		return nil, mobileV1.ErrorUnauthorized("invalid refresh token")
	}

	if err := s.authenticator.VerifyRefreshToken(ctx, authenticationV1.ClientType_app, userId, jti, req.GetRefreshToken()); err != nil {
		return nil, mobileV1.ErrorUnauthorized("refresh token verification failed")
	}

	tokenPayload := &authenticationV1.UserTokenPayload{
		UserId:   userId,
		Username: trans.Ptr(username),
	}

	accessToken, refreshToken, err := s.authenticator.CreateUserToken(ctx, authenticationV1.ClientType_app, tokenPayload)
	if err != nil {
		return nil, mobileV1.ErrorBadRequest("create token failed: %v", err)
	}

	return &mobileV1.MobileLoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(15 * 60),
	}, nil
}

func (s *MobileWechatAuthService) createTokenResponse(ctx context.Context, userID uint32) (*mobileV1.MobileLoginResponse, error) {
	s.log.WithContext(ctx).Infof("createTokenResponse: userID=%d", userID)

	// 使用 SystemViewer 上下文，避免 TenantPrivacy 策略拒绝查询
	sysCtx := viewer.NewSystemViewerContext(ctx)

	var mobile string
	phoneCred, phoneErr := s.entClient.Client().UserCredential.Query().
		Where(
			usercredential.UserIDEQ(userID),
			usercredential.IdentityTypeEQ(usercredential.IdentityTypePhone),
		).
		Only(sysCtx)
	if phoneErr != nil {
		s.log.WithContext(ctx).Warnf("createTokenResponse: phone credential query failed for userID=%d: %v", userID, phoneErr)
		// 降级：从 User 表直接读取 mobile 字段
		entUser, userErr := s.entClient.Client().User.Get(sysCtx, userID)
		if userErr != nil {
			s.log.WithContext(ctx).Warnf("createTokenResponse: user query failed for userID=%d: %v", userID, userErr)
		} else if entUser != nil && entUser.Mobile != nil {
			mobile = *entUser.Mobile
			s.log.WithContext(ctx).Infof("createTokenResponse: fallback to User.mobile=%s for userID=%d", mobile, userID)
		}
	} else if phoneCred != nil && phoneCred.Identifier != nil {
		mobile = *phoneCred.Identifier
		s.log.WithContext(ctx).Infof("createTokenResponse: phone credential found, mobile=%s", mobile)
	} else {
		s.log.WithContext(ctx).Warnf("createTokenResponse: no phone credential found for userID=%d", userID)
	}

	var nickname, avatar string
	entUser, err := s.entClient.Client().User.Get(sysCtx, userID)
	if err != nil {
		s.log.WithContext(ctx).Warnf("createTokenResponse: failed to get user %d: %v", userID, err)
	} else if entUser != nil {
		nickname = derefStr(entUser.Nickname)
		avatar = derefStr(entUser.Avatar)
		s.log.WithContext(ctx).Infof("createTokenResponse: user %d name=%s avatar=%s", userID, nickname, avatar)
	}

	tokenPayload := &authenticationV1.UserTokenPayload{
		UserId:   userID,
		Username: trans.Ptr(fmt.Sprintf("wechat_%d", userID)),
	}

	accessToken, refreshToken, err := s.authenticator.CreateUserToken(sysCtx, authenticationV1.ClientType_app, tokenPayload)
	if err != nil {
		return nil, mobileV1.ErrorBadRequest("创建令牌失败: %v", err)
	}

	s.log.WithContext(ctx).Infof("createTokenResponse: token created for userID=%d, mobile=%s", userID, mobile)

	return &mobileV1.MobileLoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(15 * 60),
		UserInfo: &mobileV1.MobileUserInfo{
			Mobile: mobile,
			Name:   nickname,
			Avatar: avatar,
		},
	}, nil
}

// upsertWechatMiniBinding 创建或更新 WechatMiniBinding 记录
func (s *MobileWechatAuthService) upsertWechatMiniBinding(ctx context.Context, userID uint32, openID string) {
	now := time.Now()
	appID := s.wechatClient.AppID()

	err := s.entClient.Client().WechatMiniBinding.Create().
		SetUserID(userID).
		SetEnv("release").
		SetSubAppID(appID).
		SetSubOpenID(openID).
		SetLastLoginAt(now).
		OnConflictColumns(
			wechatminibinding.FieldEnv,
			wechatminibinding.FieldSubAppID,
			wechatminibinding.FieldUserID,
		).
		UpdateSubOpenID().
		UpdateLastLoginAt().
		Exec(ctx)
	if err != nil {
		s.log.Errorf("upsertWechatMiniBinding failed: %v", err)
	}
}

// derefStr 安全解引用 *string
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
