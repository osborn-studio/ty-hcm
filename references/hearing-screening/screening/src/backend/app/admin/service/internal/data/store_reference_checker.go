package data

import "context"

// StoreReferenceChecker 门店引用计数校验器（STO-R03 删除前置校验的扩展点）。
// ACT（活动协办门店）/ FOL（回访预约）/ VER（核销）/ 店员（ACTIVE 绑定）各域实现本接口并在
// NewStoreReferenceCheckers 中注册，即自动纳入门店删除校验；
// 购机记录不单独反查（模块 PRD v1.1 修订⑤：购机隶属核销链路，无门店外键）。
type StoreReferenceChecker interface {
	// Name 校验器名称（用于日志与排障）
	Name() string
	// CountStoreReferences 统计指定门店被本域引用的记录数（必须聚合计数查询，禁止循环逐条查库）
	CountStoreReferences(ctx context.Context, storeId uint32) (int64, error)
}

// NewStoreReferenceCheckers 汇总全部引用校验器（Wire Provider，P1-11）。
// 此前 M1 返回 nil（空转放行）；ACT/FOL/VER/店员四域均已建表，此处注册真实校验器：
// 门店删除时任一域计数 >0 即拒绝删除（见 store_service.checkStoreReferences）。
func NewStoreReferenceCheckers(
	actStoreRepo *ActivityStoreRepo,
	journeyRepo *FolSubjectJourneyRepo,
	verRepo *VerificationRepo,
	storeUserRepo *StoreUserRepo,
) []StoreReferenceChecker {
	return []StoreReferenceChecker{
		actStoreRefChecker{repo: actStoreRepo},
		folAppointRefChecker{repo: journeyRepo},
		verVerifyRefChecker{repo: verRepo},
		storeUserRefChecker{repo: storeUserRepo},
	}
}

// actStoreRefChecker ACT 协办门店引用校验器。
type actStoreRefChecker struct{ repo *ActivityStoreRepo }

func (c actStoreRefChecker) Name() string { return "act_activity_store" }
func (c actStoreRefChecker) CountStoreReferences(ctx context.Context, storeId uint32) (int64, error) {
	return c.repo.CountByStore(ctx, storeId)
}

// folAppointRefChecker FOL 回访预约引用校验器（按预约门店反查）。
type folAppointRefChecker struct{ repo *FolSubjectJourneyRepo }

func (c folAppointRefChecker) Name() string { return "fol_appointment" }
func (c folAppointRefChecker) CountStoreReferences(ctx context.Context, storeId uint32) (int64, error) {
	return c.repo.CountByAppointedStore(ctx, storeId)
}

// verVerifyRefChecker VER 核销记录引用校验器（按实际核销门店反查）。
type verVerifyRefChecker struct{ repo *VerificationRepo }

func (c verVerifyRefChecker) Name() string { return "ver_verification" }
func (c verVerifyRefChecker) CountStoreReferences(ctx context.Context, storeId uint32) (int64, error) {
	return c.repo.CountByStore(ctx, storeId)
}

// storeUserRefChecker 店员 ACTIVE 绑定引用校验器。
type storeUserRefChecker struct{ repo *StoreUserRepo }

func (c storeUserRefChecker) Name() string { return "store_user_binding" }
func (c storeUserRefChecker) CountStoreReferences(ctx context.Context, storeId uint32) (int64, error) {
	return c.repo.CountActiveByStore(ctx, storeId)
}
