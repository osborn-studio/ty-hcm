// 本人在职资料：人员只从当前会话的绑定找出，返回字段固定，敏感内容在查询里就不读取。
package directory

import (
	"cmp"
	"context"
	"log"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MyProfile 本人资料的全部对外字段，增减都要先改约定和白名单测试。
type MyProfile struct {
	Linked bool           `json:"linked"` // 账号是否关联到本企业的有效档案
	Name   string         `json:"name"`   // 保留档案的姓名
	Jobs   []MyProfileJob `json:"jobs"`   // 今天有效的工作，每家公司一组，先入职的在前
}

// MyProfileJob 一份在职工作今天的主岗信息，不含工资、编制、审批意见和离职安排。
type MyProfileJob struct {
	Company    string `json:"company"`    // 公司名称
	StaffNo    string `json:"staffNo"`    // 本公司工号，没有登记时为空
	Department string `json:"department"` // 部门名称，旧任职没有登记部门时为空
	Store      string `json:"store"`      // 门店名称
	Position   string `json:"position"`   // 岗位名称
	Supervisor string `json:"supervisor"` // 直属上级姓名，没有设置时为空
	Relation   string `json:"relation"`   // 用工类型
	Status     string `json:"status"`     // 试用期或正式
	HiredOn    string `json:"hiredOn"`    // 入职日期
}

// profileWork 一份工作在装配过程中的中间结果。
type profileWork struct {
	job        *ent.HcmPerEmployment // 雇佣，只含装配需要的列
	day        string                // 原账套时区的今天
	seg        *ent.HcmPerSegment    // 今天有效的主岗
	status     string                // 今天的状态编码
	relation   string                // 今天的用工类型编码
	staffNo    string                // 今天的工号
	supervisor string                // 上级姓名
}

// profileLoad 一次本人资料读取，所有查询都在会话给出的只读快照里完成。
type profileLoad struct {
	ctx    context.Context
	db     *ent.Client
	scope  identity.ProfileScope
	tenant int64                  // 当前企业
	merged profileChain           // 本企业的档案归并关系
	people []int64                // 本人保留档案和已并入的原档案
	works  map[int64]*profileWork // 按雇佣编号存放的有效工作
}

// ReadMyProfile 读取当前登录人自己的资料；入职专用账号没有在职工作时拒绝。
func ReadMyProfile(ctx context.Context, auth *identity.Manager, token string) (MyProfile, error) {
	return identity.WithProfileSession(ctx, auth, token, ReadProfile)
}

// ReadProfile 在已核过身份的只读快照里取本人资料，网页和 AI 只读接口共用同一段判断。
func ReadProfile(ctx context.Context, db *ent.Client, k identity.ProfileScope) (MyProfile, error) {
	out, err := newProfileLoad(ctx, db, k).load()
	if err == nil && k.Dedicated && len(out.Jobs) == 0 {
		return MyProfile{}, roles.ErrForbidden
	}
	return out, err
}

// DedicatedProfile 入职专用会话是否已有在职工作，供菜单判断；普通会话一律回答否。
func DedicatedProfile(ctx context.Context, auth *identity.Manager, token string) (bool, error) {
	return identity.WithProfileSession(ctx, auth, token, func(ctx context.Context, db *ent.Client, k identity.ProfileScope) (bool, error) {
		if !k.Dedicated {
			return false, nil
		}
		out, err := newProfileLoad(ctx, db, k).load()
		return len(out.Jobs) > 0, err
	})
}

// newProfileLoad 每次读取独立建立，不跨请求保留任何资料。
func newProfileLoad(ctx context.Context, db *ent.Client, k identity.ProfileScope) *profileLoad {
	return &profileLoad{ctx: ctx, db: db, scope: k, tenant: int64(k.Tenant), works: map[int64]*profileWork{}}
}

// load 先找到本人档案，再逐步补齐工作；查询失败一律报错，不降级成没有关联。
func (r *profileLoad) load() (MyProfile, error) {
	root, err := r.person()
	if err != nil {
		return MyProfile{}, err
	}
	if root == nil {
		return MyProfile{Jobs: []MyProfileJob{}}, nil
	}
	// 某一步之后没有剩下有效工作，就不必再查后面的内容。
	for _, step := range []func() error{r.employments, r.calendars, r.exits, r.segments, r.terms, r.numbers, r.supervisors} {
		if err = step(); err != nil {
			return MyProfile{}, err
		}
		if len(r.works) == 0 {
			break
		}
	}
	jobs, err := r.jobs()
	if err != nil {
		return MyProfile{}, err
	}
	return MyProfile{Linked: true, Name: root.DisplayName, Jobs: jobs}, nil
}

// conflict 归并关系核不清时与没有档案同样回答，后台只记企业和绑定编号供人工处理。
func (r *profileLoad) conflict() {
	log.Printf("PER_PROFILE_LINK_CONFLICT tenant=%d binding=%d", r.tenant, r.scope.Binding)
}

// ids 当前仍有效的雇佣编号。
func (r *profileLoad) ids() []int64 {
	return slices.Collect(maps.Keys(r.works))
}

// sorted 按入职日期排序，同一天入职的按雇佣编号固定先后。
func (r *profileLoad) sorted() []*profileWork {
	return slices.SortedFunc(maps.Values(r.works), func(a, b *profileWork) int {
		return cmp.Or(cmp.Compare(a.hired(), b.hired()), cmp.Compare(a.job.ID, b.job.ID))
	})
}
