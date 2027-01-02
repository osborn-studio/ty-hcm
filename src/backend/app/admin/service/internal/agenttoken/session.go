// 令牌每次使用时的核对。取数在只读快照里进行，读完再核一遍，途中失效的不返回内容。
package agenttoken

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	t "go-wind-admin/app/admin/service/internal/data/ent/hcmagenttoken"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/throttle"
	"go-wind-admin/pkg/entgo/viewer"
)

// tokenForm 令牌的固定写法。网页登录的凭据不是这种写法，直接当作没有登录。
var tokenForm = regexp.MustCompile(`^` + tokenMark + `[A-Za-z0-9_-]{43}$`)

// visit 已经核过的一次使用。
type visit struct {
	row    *ent.HcmAgentToken   // 令牌记录
	holder identity.AgentHolder // 本人现在的身份
}

// visitWork 在只读快照里执行。
type visitWork func(context.Context, *ent.Client, visit) error

// Read 按约定的次序核对令牌、本人、范围和账套，再在同一只读快照里取数。
func (s *Service) Read(r *http.Request, need agentaccess.Scope, read agentaccess.Reader) error {
	return s.within(r, func(ctx context.Context, db *ent.Client, v visit) error {
		g, err := admit(ctx, db, v, need)
		if err != nil {
			return err
		}
		return read(ctx, db, g)
	})
}

// within 一次使用的共同外层：快照内核对和取数，快照外再核一遍，最后记下使用时间。
func (s *Service) within(r *http.Request, work visitWork) error {
	if !s.Enabled() {
		return agentaccess.ErrClosed
	}
	ctx, token := viewer.NewSystemViewerContext(r.Context()), bearer(r)
	row, err := s.snapshot(ctx, token, work)
	if err == nil {
		// 新的一次读取能看到快照之后的撤销、停用和改口令。
		_, err = s.recognize(ctx, s.db, token)
	}
	if errors.Is(err, agentaccess.ErrToken) {
		return s.stray(ctx)
	}
	if err == nil {
		s.touch(ctx, row)
	}
	return err
}

// bearer 只认请求头。写法不对的返回空文字。
func bearer(r *http.Request) string {
	kind, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(kind, "Bearer") || !tokenForm.MatchString(token) {
		return ""
	}
	return token
}

// stray 无效令牌按来源地址计次。没有令牌、到期、撤销和停用都走这里，说法相同。
func (s *Service) stray(ctx context.Context) error {
	if wait, ok := s.strays.TakeSource(ctx); !ok {
		return busy(throttle.Seconds(wait))
	}
	return agentaccess.ErrToken
}

// snapshot 核对和取数在同一只读快照，数据库保证不能写入。
func (s *Service) snapshot(ctx context.Context, token string, work visitWork) (*ent.HcmAgentToken, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	v, err := s.recognize(ctx, tx.Client(), token)
	if err != nil {
		return nil, err
	}
	// 使用记录只写编号，不论后面成不成功。
	note(ctx, v.row.ID)
	if wait, ok := s.uses.Take(strconv.FormatInt(v.row.ID, 10)); !ok {
		return nil, busy(throttle.Seconds(wait))
	}
	return v.row, work(ctx, tx.Client(), v)
}

// recognize 按摘要找令牌，再核对本人。任何一项不对都是同一个错误。
func (s *Service) recognize(ctx context.Context, db *ent.Client, token string) (visit, error) {
	if token == "" {
		return visit{}, agentaccess.ErrToken
	}
	row, err := db.HcmAgentToken.Query().Where(t.TokenDigest(digest(token))).Where(live(s.Now())...).Only(ctx)
	if ent.IsNotFound(err) {
		return visit{}, agentaccess.ErrToken
	}
	if err != nil {
		return visit{}, err
	}
	// 账号、口令、成员和代次要与签发时完全相同。
	h, err := s.auth.AgentHolder(ctx, db, keyOf(row))
	if errors.Is(err, identity.ErrUnauthenticated) {
		return visit{}, agentaccess.ErrToken
	}
	return visit{row: row, holder: h}, err
}

// admit 范围要在令牌里，本人现在也要有。本人资料不看账套，其他三项进入令牌选定的账套。
func admit(ctx context.Context, db *ent.Client, v visit, need agentaccess.Scope) (agentaccess.Grant, error) {
	if !slices.Contains(v.row.Scopes, string(need)) {
		return agentaccess.Grant{}, agentaccess.ErrScope
	}
	// 入职专用账号离职以后没有在职工作，不能再读。
	if err := formal(ctx, db, v.holder); err != nil {
		return agentaccess.Grant{}, lost(err)
	}
	if need == agentaccess.ProfileSelf {
		return agentaccess.Grant{Actor: v.holder.Plain(), Profile: v.holder.Profile}, nil
	}
	// 数据库保证有账套范围的令牌一定选了账套，所以这里可以直接取。
	a, have, err := enter(ctx, db, v.holder, *v.row.BookID)
	if err == nil && !slices.Contains(have, string(need)) {
		err = ErrScopes
	}
	return agentaccess.Grant{Actor: a}, lost(err)
}

// lost 现在没有这项权限时换成给命令行的说法，故障原样返回。
func lost(err error) error {
	if errors.Is(err, ErrScopes) || errors.Is(err, ErrEntryOnly) {
		return agentaccess.ErrScope
	}
	return err
}

// touch 最后使用时间最多十分钟写一次。写不成不影响这次读取，只记日志。
func (s *Service) touch(ctx context.Context, row *ent.HcmAgentToken) {
	now := s.Now().UTC()
	stale := now.Add(-touchEvery)
	if row.LastUsedAt != nil && row.LastUsedAt.After(stale) {
		return
	}
	// 同时来的几次请求只有一次写进去。
	err := s.db.HcmAgentToken.Update().Where(t.ID(row.ID), t.Or(t.LastUsedAtIsNil(), t.LastUsedAtLTE(stale))).SetLastUsedAt(now).Exec(ctx)
	if err != nil {
		log.Printf("AGENT_TOUCH_FAILED token=%d type=%T", row.ID, err)
	}
}

// zone 给命令行的时间固定写东八区，与约定里的例子一致。
var zone = time.FixedZone("", 8*60*60)

// tokenStatus 令牌自己的情况。任何有效令牌都能看，不返回编号、账号和姓名。
type tokenStatus struct {
	DeviceName string   `json:"deviceName"` // 网页上显示的名字
	Scopes     []string `json:"scopes"`     // 令牌的范围
	Book       string   `json:"book"`       // 账套名称，没有选时为空
	ExpiresAt  string   `json:"expiresAt"`  // 到期时间
}

// describe 取回时和查询时用同一份内容。
func describe(row *ent.HcmAgentToken, book string) tokenStatus {
	return tokenStatus{DeviceName: row.DeviceName, Scopes: row.Scopes, Book: book, ExpiresAt: row.ExpiresAt.In(zone).Format(time.RFC3339)}
}

// own 查令牌自己的情况。
func (s *Service) own(r *http.Request) (tokenStatus, error) {
	var out tokenStatus
	err := s.within(r, func(ctx context.Context, db *ent.Client, v visit) error {
		book, err := bookName(ctx, db, v.row)
		out = describe(v.row, book)
		return err
	})
	return out, err
}
