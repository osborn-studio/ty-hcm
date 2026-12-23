package data

import (
	"context"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	storeV1 "go-wind-admin/api/gen/go/store/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	entstore "go-wind-admin/app/admin/service/internal/data/ent/store"
)

// StoreListFilter 门店列表过滤条件（keyword 名称/编码模糊，status 状态精确）
type StoreListFilter struct {
	Keyword string // 关键字（服务端转义 LIKE 通配符，STO-R13）
	Status  string // 门店状态（ENABLED/DISABLED，空串不过滤）
}

// StoreCreateParams 创建门店参数
type StoreCreateParams struct {
	Data       *storeV1.Store // 门店可写字段
	VerifyCode string         // 首个二维码验证码（STO-R06）
	OperatorId uint32         // 操作人用户ID
	TenantId   uint32         // 租户ID
}

// StoreCreateResult 创建门店结果
type StoreCreateResult struct {
	Id   uint32 // 新门店ID
	Code string // 最终编码（含自动生成）
}

// StoreUpdateParams 更新门店参数（乐观锁协议，设计文档 §3.1）
type StoreUpdateParams struct {
	Id         uint32         // 门店ID
	Data       *storeV1.Store // 更新字段载荷
	MaskPaths  []string       // 归一化后的驼峰 mask 路径（服务层已白名单校验）
	Version    uint32         // 请求携带的乐观锁版本号
	OperatorId uint32         // 操作人用户ID
}

// StoreQrRefreshParams 刷新验证码参数
type StoreQrRefreshParams struct {
	Id         uint32 // 门店ID
	NewCode    string // 新验证码
	OperatorId uint32 // 操作人用户ID
}

// StoreQrRefreshResult 刷新验证码结果（旧码用于审计留痕 BR-03/STO-R09）
type StoreQrRefreshResult struct {
	OldCode   string // 被覆盖的旧验证码
	StoreName string // 门店名称（成品图落款用）
}

// StoreRepo 门店数据仓库（逻辑删除红线：全部查询必须经 aliveQuery 携带 deleted_token=0）
type StoreRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper          *mapper.CopierMapper[storeV1.Store, ent.Store]
	statusConverter *mapper.EnumTypeConverter[storeV1.Store_Status, entstore.Status]
	repository      *entCrud.Repository[
		ent.StoreQuery, ent.StoreSelect,
		ent.StoreCreate, ent.StoreCreateBulk,
		ent.StoreUpdate, ent.StoreUpdateOne,
		ent.StoreDelete,
		predicate.Store,
		storeV1.Store, ent.Store,
	]
}

// NewStoreRepo 创建门店数据仓库
func NewStoreRepo(
	ctx *bootstrap.Context,
	entClient *entCrud.EntClient[*ent.Client],
) *StoreRepo {
	r := &StoreRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/store"),
		mapper:    mapper.NewCopierMapper[storeV1.Store, ent.Store](),
		statusConverter: mapper.NewEnumTypeConverter[storeV1.Store_Status, entstore.Status](
			storeV1.Store_Status_name, storeV1.Store_Status_value),
	}
	// 构造 go-crud 泛型仓库
	r.repository = entCrud.NewRepository[
		ent.StoreQuery, ent.StoreSelect,
		ent.StoreCreate, ent.StoreCreateBulk,
		ent.StoreUpdate, ent.StoreUpdateOne,
		ent.StoreDelete,
		predicate.Store,
		storeV1.Store, ent.Store,
	](r.mapper)
	// 注册时间与枚举转换器（DTO↔Entity 映射必须）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	r.mapper.AppendConverters(r.statusConverter.NewConverterPair())
	return r
}

// aliveQuery 返回携带存活过滤（deleted_token=0）的查询构造器——本仓库所有查询的统一入口（红线）
func (r *StoreRepo) aliveQuery() *ent.StoreQuery {
	return r.entClient.Client().Store.Query().Where(entstore.DeletedTokenEQ(0))
}

// List 分页查询门店列表（仅存活记录；默认按更新时间倒序，STO-R12）
func (r *StoreRepo) List(ctx context.Context, req *paginationV1.PagingRequest, filter *StoreListFilter) (*storeV1.ListStoreResponse, error) {
	// 入参防御
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 基础查询：存活过滤 + 业务过滤谓词
	builder := r.aliveQuery().Where(r.filterPredicates(filter)...)
	// 默认按更新时间倒序（STO-R12）；前端显式传 order_by 时以其为准（go-crud 追加排序）
	if len(req.GetOrderBy()) == 0 {
		builder = builder.Order(entstore.ByUpdatedAt(sql.OrderDesc()))
	}
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		r.log.Errorf("查询门店列表失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query store list failed")
	}
	// 空结果返回零值响应
	if ret == nil {
		return &storeV1.ListStoreResponse{Total: 0, Items: nil}, nil
	}
	return &storeV1.ListStoreResponse{Total: ret.Total, Items: ret.Items}, nil
}

// filterPredicates 组装列表过滤谓词：keyword 名称/编码 OR 模糊（通配符转义）、status 精确
func (r *StoreRepo) filterPredicates(filter *StoreListFilter) []predicate.Store {
	var preds []predicate.Store
	if filter == nil {
		return preds
	}
	// 关键字模糊匹配：名称 OR 编码（STO-R13）
	if filter.Keyword != "" {
		kw := "%" + escapeLikeKeyword(filter.Keyword) + "%"
		preds = append(preds, entstore.Or(
			predicate.Store(func(s *sql.Selector) { s.Where(sql.Like(entstore.FieldName, kw)) }),
			predicate.Store(func(s *sql.Selector) { s.Where(sql.Like(entstore.FieldCode, kw)) }),
		))
	}
	// 状态精确过滤
	if filter.Status != "" {
		preds = append(preds, entstore.StatusEQ(entstore.Status(filter.Status)))
	}
	return preds
}

// Get 查询门店详情（仅存活记录；Store 消息物理不含验证码类字段）
func (r *StoreRepo) Get(ctx context.Context, id uint32) (*storeV1.Store, error) {
	row, err := r.queryAliveRow(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.mapper.ToDTO(row), nil
}

// GetQrCodeInfo 查询二维码相关信息（原始实体行：含 qr* 字段与名称；仅供 store:qrcode:* 权限链路使用）
func (r *StoreRepo) GetQrCodeInfo(ctx context.Context, id uint32) (*ent.Store, error) {
	return r.queryAliveRow(ctx, id)
}

// queryAliveRow 按 ID 查询存活门店行，未命中返回业务异常
func (r *StoreRepo) queryAliveRow(ctx context.Context, id uint32) (*ent.Store, error) {
	row, err := r.aliveQuery().Where(entstore.IDEQ(id)).Only(ctx)
	if err != nil {
		// 记录不存在属业务异常，其余为系统异常
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("门店不存在")
		}
		r.log.Errorf("查询门店失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query store failed")
	}
	return row, nil
}

// Create 创建门店：同一事务内完成插入与（编码未填时）主键序号回填编码（DD-02，并发安全）
func (r *StoreRepo) Create(ctx context.Context, params *StoreCreateParams) (*StoreCreateResult, error) {
	// 入参防御
	if params == nil || params.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	var result *StoreCreateResult
	// 事务保证插入与编码回填的原子性
	err := r.withTx(ctx, func(tx *ent.Tx) error {
		row, err := r.insertStore(ctx, tx, params)
		if err != nil {
			return err
		}
		code, err := r.fillAutoCode(ctx, tx, row, params.Data.GetCode())
		if err != nil {
			return err
		}
		result = &StoreCreateResult{Id: row.ID, Code: code}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// insertStore 插入门店行（手填编码直接写入；未填保持 NULL 待回填，NULL 不参与唯一冲突）
func (r *StoreRepo) insertStore(ctx context.Context, tx *ent.Tx, params *StoreCreateParams) (*ent.Store, error) {
	builder := tx.Store.Create()
	// 写入业务字段与系统字段
	r.applyCreateBusinessFields(builder, params.Data)
	r.applyCreateSystemFields(builder, params)
	row, err := builder.Save(ctx)
	if err != nil {
		return nil, r.mapStoreWriteError(err, "创建门店")
	}
	return row, nil
}

// applyCreateBusinessFields 写入创建请求中的业务字段（qr*/version/审计字段除外）
func (r *StoreRepo) applyCreateBusinessFields(builder *ent.StoreCreate, storeData *storeV1.Store) {
	builder.
		SetNillableName(storeData.Name).
		SetNillableProvince(storeData.Province).
		SetNillableCity(storeData.City).
		SetNillableDistrict(storeData.District).
		SetNillableAddress(storeData.Address).
		SetNillableLongitude(storeData.Longitude).
		SetNillableLatitude(storeData.Latitude).
		SetNillablePhone(storeData.Phone).
		SetNillableCustomerServiceQrURL(storeData.CustomerServiceQrUrl).
		SetNillableRemark(storeData.Remark).
		SetStatus(createStoreStatus(storeData))
	// 手填编码直接写入；未填保持 NULL，由 fillAutoCode 回填
	if storeData.GetCode() != "" {
		builder.SetCode(storeData.GetCode())
	}
}

// createStoreStatus 取创建请求携带的门店状态；未携带时回退默认启用（STO-R01）。
// 新建抽屉的状态单选可提交 DISABLED，不能无条件写死 ENABLED。
func createStoreStatus(storeData *storeV1.Store) entstore.Status {
	// 未显式指定状态 → 默认启用
	if storeData.Status == nil {
		return entstore.StatusEnabled
	}
	return entstore.Status(storeData.GetStatus().String())
}

// applyCreateSystemFields 写入系统字段：首个验证码/版本号/操作人/租户/时间（STO-R06）
// 注意：status 属业务字段（可由请求指定），在 applyCreateBusinessFields 中写入
func (r *StoreRepo) applyCreateSystemFields(builder *ent.StoreCreate, params *StoreCreateParams) {
	now := time.Now()
	builder.
		SetQrVerifyCode(params.VerifyCode).
		SetQrRefreshedAt(now).
		SetQrRefreshedBy(params.OperatorId).
		SetVersion(1).
		SetDeletedToken(0).
		SetTenantID(params.TenantId).
		SetCreatedBy(params.OperatorId).
		SetCreatedAt(now).
		// updated_at 与 created_at 同步初始化：列表默认按 -updated_at 倒序（STO-R12），
		// 留 NULL 会让新建门店的「最近更新时间」列为空且排序无依据
		SetUpdatedAt(now)
}

// fillAutoCode 编码未填时以主键序号生成 ST+6位编码并回填（DD-02：主键序列原子分配，并发不重复）
func (r *StoreRepo) fillAutoCode(ctx context.Context, tx *ent.Tx, row *ent.Store, manualCode string) (string, error) {
	// 手填编码无需回填
	if manualCode != "" {
		return manualCode, nil
	}
	// 以主键序号格式化自动编码（id 超过 6 位自然增位）
	code := fmt.Sprintf("ST%06d", row.ID)
	if err := tx.Store.UpdateOneID(row.ID).SetCode(code).Exec(ctx); err != nil {
		// 极低概率撞击手填编码（设计文档 §3.2 已知边界）：提示改为手动指定
		if isUniqueViolation(err) {
			return "", adminV1.ErrorBadRequest("门店编码已存在，请手动指定编码后重试")
		}
		r.log.Errorf("回填门店编码失败: %s", err.Error())
		return "", adminV1.ErrorInternalServerError("生成门店编码失败")
	}
	return code, nil
}

// Update 按 mask 部分更新（乐观锁：WHERE id AND version AND 存活；命中 0 行时区分冲突/不存在）
func (r *StoreRepo) Update(ctx context.Context, params *StoreUpdateParams) error {
	// 入参防御
	if params == nil || params.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	// 乐观锁条件更新（设计文档 §3.1）
	builder := r.entClient.Client().Store.Update().
		Where(entstore.IDEQ(params.Id), entstore.VersionEQ(params.Version), entstore.DeletedTokenEQ(0))
	r.applyUpdateFields(builder, params.Data, params.MaskPaths)
	builder.AddVersion(1).SetUpdatedBy(params.OperatorId).SetUpdatedAt(time.Now())
	affected, err := builder.Save(ctx)
	if err != nil {
		return r.mapStoreWriteError(err, "更新门店")
	}
	// 命中 0 行：区分版本冲突与记录不存在
	if affected == 0 {
		return r.resolveUpdateMiss(ctx, params.Id)
	}
	return nil
}

// resolveUpdateMiss 更新命中 0 行的原因判定：存活记录存在→版本冲突；否则门店不存在
func (r *StoreRepo) resolveUpdateMiss(ctx context.Context, id uint32) error {
	exists, err := r.aliveQuery().Where(entstore.IDEQ(id)).Exist(ctx)
	if err != nil {
		r.log.Errorf("更新冲突判定查询失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("update store failed")
	}
	// 存活记录存在说明是版本落后（PRD 文案表）
	if exists {
		return adminV1.ErrorBadRequest("数据已被他人修改，请刷新后重试")
	}
	return adminV1.ErrorNotFound("门店不存在")
}

// applyUpdateFields 按 mask 白名单逐字段应用更新（mask 已在服务层归一化并校验）
func (r *StoreRepo) applyUpdateFields(builder *ent.StoreUpdate, storeData *storeV1.Store, paths []string) {
	for _, p := range paths {
		// 先尝试基础字段，再尝试地址字段
		if !r.applyBaseField(builder, storeData, p) {
			r.applyAddressField(builder, storeData, p)
		}
	}
}

// applyBaseField 应用基础字段更新，命中返回 true
func (r *StoreRepo) applyBaseField(builder *ent.StoreUpdate, storeData *storeV1.Store, path string) bool {
	switch path {
	case "name":
		builder.SetNillableName(storeData.Name)
	case "status":
		builder.SetStatus(entstore.Status(storeData.GetStatus().String()))
	case "phone":
		builder.SetNillablePhone(storeData.Phone)
	case "customerServiceQrUrl":
		builder.SetNillableCustomerServiceQrURL(storeData.CustomerServiceQrUrl)
	case "remark":
		builder.SetNillableRemark(storeData.Remark)
	default:
		return false
	}
	return true
}

// applyAddressField 应用地址组字段更新
func (r *StoreRepo) applyAddressField(builder *ent.StoreUpdate, storeData *storeV1.Store, path string) {
	switch path {
	case "province":
		builder.SetNillableProvince(storeData.Province)
	case "city":
		builder.SetNillableCity(storeData.City)
	case "district":
		builder.SetNillableDistrict(storeData.District)
	case "address":
		builder.SetNillableAddress(storeData.Address)
	case "longitude":
		builder.SetNillableLongitude(storeData.Longitude)
	case "latitude":
		builder.SetNillableLatitude(storeData.Latitude)
	}
}

// Delete 逻辑删除：deleted_token 置为行ID释放名称/编码占用（STO-R04）；重复删除命中 0 行返回不存在（幂等）
func (r *StoreRepo) Delete(ctx context.Context, id uint32, operatorId uint32) error {
	affected, err := r.entClient.Client().Store.Update().
		Where(entstore.IDEQ(id), entstore.DeletedTokenEQ(0)).
		SetDeletedAt(time.Now()).
		SetDeletedToken(uint64(id)).
		SetDeletedBy(operatorId).
		Save(ctx)
	if err != nil {
		r.log.Errorf("删除门店失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete store failed")
	}
	// 命中 0 行：门店不存在或已删除
	if affected == 0 {
		return adminV1.ErrorNotFound("门店不存在")
	}
	return nil
}

// RefreshQrCode 刷新验证码：事务内行锁读旧码 → 原子覆盖新码（旧码立即失效，STO-R09）
func (r *StoreRepo) RefreshQrCode(ctx context.Context, params *StoreQrRefreshParams) (*StoreQrRefreshResult, error) {
	// 入参防御
	if params == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	var result *StoreQrRefreshResult
	err := r.withTx(ctx, func(tx *ent.Tx) error {
		old, err := r.lockAliveRow(ctx, tx, params.Id)
		if err != nil {
			return err
		}
		// 留存旧码与名称（审计与落款用）
		result = &StoreQrRefreshResult{OldCode: derefString(old.QrVerifyCode), StoreName: derefString(old.Name)}
		// 覆盖写入新码与刷新审计字段
		return tx.Store.UpdateOneID(params.Id).
			SetQrVerifyCode(params.NewCode).
			SetQrRefreshedAt(time.Now()).
			SetQrRefreshedBy(params.OperatorId).
			Exec(ctx)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// lockAliveRow 事务内行锁读取存活门店（Ent lock feature：ForUpdate 串行化并发刷新）
func (r *StoreRepo) lockAliveRow(ctx context.Context, tx *ent.Tx, id uint32) (*ent.Store, error) {
	row, err := tx.Store.Query().
		Where(entstore.IDEQ(id), entstore.DeletedTokenEQ(0)).
		ForUpdate().Only(ctx)
	if err != nil {
		// 未命中为业务异常
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("门店不存在")
		}
		r.log.Errorf("行锁查询门店失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("refresh qrcode failed")
	}
	return row, nil
}

// UpdateQrImageUrl 回填二维码成品图地址（补偿写：不递增 version，设计文档 §3.3）
func (r *StoreRepo) UpdateQrImageUrl(ctx context.Context, id uint32, imageUrl string) error {
	_, err := r.entClient.Client().Store.Update().
		Where(entstore.IDEQ(id), entstore.DeletedTokenEQ(0)).
		SetQrImageURL(imageUrl).
		Save(ctx)
	if err != nil {
		r.log.Errorf("回填二维码图片地址失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("update qr image url failed")
	}
	return nil
}

// withTx 在事务中执行 fn：业务失败回滚，成功提交
func (r *StoreRepo) withTx(ctx context.Context, fn func(tx *ent.Tx) error) error {
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		r.log.Errorf("开启事务失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("begin tx failed")
	}
	// 业务函数失败即回滚
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	// 提交事务
	if err = tx.Commit(); err != nil {
		r.log.Errorf("提交事务失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("commit tx failed")
	}
	return nil
}

// mapStoreWriteError 写库错误映射：唯一约束冲突按索引名区分名称/编码重复（PRD §5.1 文案表），其余系统异常
func (r *StoreRepo) mapStoreWriteError(err error, action string) error {
	if err == nil {
		return nil
	}
	// 唯一约束冲突 → 业务异常
	if isUniqueViolation(err) {
		if strings.Contains(err.Error(), "uix_sto_store_tenant_code_del") {
			return adminV1.ErrorBadRequest("门店编码已存在")
		}
		return adminV1.ErrorBadRequest("门店名称已存在")
	}
	// 系统异常记录失败原因
	r.log.Errorf("%s失败: %s", action, err.Error())
	return adminV1.ErrorInternalServerError("%s失败", action)
}

// isUniqueViolation 判定唯一约束冲突。
// Ent 依赖英文报错文案封装 ConstraintError，本地化 PostgreSQL（如中文 locale）文案不匹配时会漏判，
// 故追加 SQLSTATE 23505（unique_violation）判定兜底。
func isUniqueViolation(err error) bool {
	if ent.IsConstraintError(err) {
		return true
	}
	return strings.Contains(err.Error(), "23505")
}

// escapeLikeKeyword 将 LIKE 关键字中的通配符按字面转义（STO-R13：% _ \ 视为普通字符）
func escapeLikeKeyword(keyword string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(keyword)
}

// derefString 安全解引用字符串指针，nil 返回空串
func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
