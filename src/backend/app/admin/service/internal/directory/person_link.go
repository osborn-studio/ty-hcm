// 账号和员工档案对应：一位管理员提交，另一位核对后才生效。待核期间账号、关联、授权和登录都不变。
package directory

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// LinkReason 不能办理的固定原因。清单里的提示和接口失败共用这一组值，页面只需要认一套。
type LinkReason string

// 原因只说明该怎么办，不透露看不到的员工是否存在、在哪家店。
const (
	LinkForbidden LinkReason = "PERSON_LINK_FORBIDDEN"   // 不是系统管理员、没有用户维护权限，或不是提交人
	LinkRoster    LinkReason = "PERSON_LINK_ROSTER"      // 没有花名册查看范围
	LinkSame      LinkReason = "PERSON_LINK_SAME_PERSON" // 核对人与提交人或员工是同一个人，或身份不明
	LinkInvalid   LinkReason = "PERSON_LINK_INVALID"     // 填写内容不符合要求
	LinkMissing   LinkReason = "PERSON_LINK_NOT_FOUND"   // 账号或申请不存在
	LinkPerson    LinkReason = "PERSON_LINK_PERSON"      // 员工已不在本人范围、已离职或姓名不可看
	LinkAccount   LinkReason = "PERSON_LINK_ACCOUNT"     // 账号已停用或有变化
	LinkPending   LinkReason = "PERSON_LINK_PENDING"     // 账号或员工已有待核申请
	LinkTaken     LinkReason = "PERSON_LINK_TAKEN"       // 员工已经对上账号
	LinkSubmitter LinkReason = "PERSON_LINK_SUBMITTER"   // 提交人的身份或资格有变化
	LinkChanged   LinkReason = "PERSON_LINK_CONFLICT"    // 看到的内容已变化，或同一请求号换了内容
	LinkName      LinkReason = "PERSON_LINK_NAME"        // 姓名不一致且没有确认
	LinkClosed    LinkReason = "PERSON_LINK_CLOSED"      // 申请已经处理
	LinkLastAdmin LinkReason = "ACCOUNT_LAST_ADMIN"      // 沿用账号管理的原因，办理后会没有管理员
)

// Error 只返回固定原因，不带人员和账号内容。
func (r LinkReason) Error() string { return string(r) }

// 员工来源。名单只用于还没有建档的人。
const (
	linkRoster = "ROSTER" // 本人看得到的花名册
	linkList   = "LIST"   // 部署端核准名单
)

// PersonLinks 对应一次当前登录的办理请求。
type PersonLinks struct {
	UserEditor                // 管理员身份、目录权限和事务
	Login      identity.Actor // 同一登录的平台身份，按本人范围读花名册
}

// linkSession 一次事务内的办理人、核对身份和合并关系，不跨请求复用。
type linkSession struct {
	PersonLinks                          // 当前请求
	roles.Editor                         // 事务、核验时刻和企业版本
	ctx          context.Context         // 本次受控查询
	review       allocation.PersonReview // 与新授权待核共用的双人规则
	aliases      map[string]string       // 已归并档案标识到保留标识
	today        time.Time               // 账套所在地的此刻，业务日期由它得出
}

// run 先核对管理员和用户维护权限，再看填写内容，没有权限的人得不到任何提示。
func (p PersonLinks) run(ctx context.Context, op roles.AccountOperation, fn func(*linkSession) error) error {
	op.Run = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		x := &linkSession{PersonLinks: p, ctx: viewer.NewSystemViewerContext(ctx), Editor: roles.Editor{Tx: tx, Actor: p.UserEditor.Actor, AccountSnapshot: s}}
		if err := x.begin(); err != nil {
			return err
		}
		return fn(x)
	}
	return p.Access.WithAccounts(ctx, p.UserEditor.Actor, op)
}

// begin 锁内重新核对权限，并取得业务日期和判断是否同一个人的依据。
func (x *linkSession) begin() error {
	err := x.authority(x.ctx, x.Tx, &command{kind: "user"}, false)
	if err != nil {
		return err
	}
	zone, err := SelfAccess{User: x.Login}.personnelLocation(x.ctx, x.Tx.Client())
	if err != nil {
		return err
	}
	x.today = x.Now.In(zone)
	// 身份和合并关系都取自同一次锁内数据。
	if x.review, err = allocation.NewPersonReview(x.ctx, x.Editor); err != nil {
		return err
	}
	x.aliases, err = perstore.PersonnelAliases(x.ctx, x.Tx, int64(x.Actor.TenantID))
	return err
}

// same 两个标识是否属于同一个自然人，合并前后的标识按保留档比较。缺少任何一方都不算同一人。
func (x *linkSession) same(one, two string) bool {
	return one != "" && two != "" && perstore.PolicyPerson(one, x.aliases) == perstore.PolicyPerson(two, x.aliases)
}

// group 一个人的全部标识，用于查出他以旧标识留下的关联。
func (x *linkSession) group(key string) []string { return perstore.PersonGroup(key, x.aliases) }

// linkText 去掉首尾空白后核对长度，空内容和数据库不能保存的字符都拒绝。
func linkText(s string, limit int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= limit
}

// linkPage 每页最多一百项，默认二十项。页码从一开始。
func linkPage(page, size uint32) (offset, limit int, err error) {
	if size > 100 || page > 1<<20 {
		return 0, 0, LinkInvalid
	}
	if size == 0 {
		size = 20
	}
	return int((max(page, 1) - 1) * size), int(size), nil
}
