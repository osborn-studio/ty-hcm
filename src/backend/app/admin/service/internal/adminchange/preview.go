// 两阶段事务共用相同的时段判定。预览在取得结果后要求外层回滚。
package adminchange

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

var errPreviewOnly = errors.New("仅回滚管理员变更预览")

// draft 票据只可供同一管理身份和同一账套确认。
type draft struct {
	actor   roles.Actor
	input   *api.AdminInput
	digest  [32]byte
	expires time.Time
}

// Preview 试算在锁内执行，回滚后才发放确认票据。
func (s *Store) Preview(ctx context.Context, a roles.Actor, in *api.AdminInput) (*api.AdminImpact, error) {
	if in == nil || !shape(in.UserId, in.Action, in.RequestKey) {
		return nil, roles.ErrInvalid
	}
	d := draft{actor: a, input: proto.Clone(in).(*api.AdminInput)}
	var out *api.AdminImpact
	op := roles.AccountOperation{Write: true, TargetID: in.UserId}
	err := s.within(ctx, a, op, func(v *state) error {
		var err error
		out, err = v.trial(&d)
		return err
	})
	if !errors.Is(err, errPreviewOnly) {
		return nil, err
	}
	out.Ticket, err = s.keep(d)
	return out, err
}

// trial 以真实事务试算，成功结果仍要求回滚。
func (v *state) trial(d *draft) (*api.AdminImpact, error) {
	if err := v.check(d.input); err != nil {
		return nil, err
	}
	d.digest = v.signature()
	next, err := v.apply()
	if err != nil {
		return nil, err
	}
	return v.impact(d.input, next), errPreviewOnly
}

// shape 限定申请标识及允许动作。
func shape(uid uint32, action, key string) bool {
	if uid == 0 || len(key) == 0 || len(key) > 128 {
		return false
	}
	for _, r := range key {
		if r < '!' || r > '~' {
			return false
		}
	}
	return action == "ADD" || action == "REMOVE" || action == "HANDOVER"
}

// check 每次确认都重新核准身份、绑定、企业版本和实际覆盖。
func (v *state) check(in *api.AdminInput) error {
	if in.GuardVersion != v.view.GuardVersion {
		return roles.ErrConflict
	}
	if err := v.load(in.UserId); err != nil {
		return err
	}
	if v.manager == "" || v.manager == v.view.PersonKey || v.view.Self {
		return roles.ErrForbidden
	}
	if !slices.Contains(v.view.Actions, in.Action) {
		return roles.ErrConflict
	}
	v.Action = in.Action
	v.Reason = strings.TrimSpace(in.Reason)
	if v.Reason == "" || utf8.RuneCountInString(in.Reason) > 500 || strings.ContainsRune(in.Reason, 0) {
		return roles.ErrInvalid
	}
	return v.period(in)
}

// period 空起始时刻按锁后确认时刻生效，撤下与交接不能携带新截止。
func (v *state) period(in *api.AdminInput) error {
	v.From = v.Now
	var err error
	if in.From != "" {
		v.From, err = time.Parse(time.RFC3339, in.From)
		v.From = v.From.UTC().Truncate(time.Microsecond)
		if err != nil || v.From.Before(v.Now) {
			return roles.ErrInvalid
		}
	}
	if in.Action == "ADD" {
		v.Until, err = time.Parse(time.RFC3339, in.Until)
		v.Until = v.Until.UTC().Truncate(time.Microsecond)
		if err != nil || !v.Until.After(v.From) {
			return roles.ErrInvalid
		}
	} else if in.Until != "" {
		return roles.ErrInvalid
	}
	return nil
}

// signature 核准人员身份和目录变化也必须重新预览。
func (v *state) signature() [32]byte {
	raw, _ := json.Marshal([]any{v.view, v.Target.Epoch, v.Target.MembershipID, v.Target.BindingID, v.manager, v.source, v.evidence})
	return sha256.Sum256(raw)
}

// apply 使用真实写入后的权威时间线计算接替缺口。
func (v *state) apply() (string, error) {
	if err := adminwrite.Apply(v.ctx, v.tx, v.Input); err != nil {
		return "", err
	}
	rows, err := adminscope.Timeline(v.ctx, v.tx.Client(), v.Actor.TenantID, v.Now)
	if err != nil {
		return "", err
	}
	gap, _ := continuity.FirstGap(v.scope(), v.Now, rows)
	return stamp(gap), nil
}

// impact 旧、新覆盖都以同一账套为依据。
func (v *state) impact(in *api.AdminInput, next string) *api.AdminImpact {
	s := v.view
	return &api.AdminImpact{Action: in.Action, BookName: s.BookName, Username: s.Username, From: in.From, Until: in.Until, GapBefore: s.GapAt,
		GapAfter: next, GuardVersion: s.GuardVersion, PersonName: s.PersonName, PersonKey: s.PersonKey}
}

// keep 未使用票据仅在本进程保留十分钟。
func (s *Store) keep(d draft) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, p := range s.drafts {
		if !p.expires.After(now) {
			delete(s.drafts, k)
		}
	}
	if len(s.drafts) >= 1024 {
		return "", roles.ErrConflict
	}
	ticket := rand.Text()
	d.expires = now.Add(10 * time.Minute)
	s.drafts[sha256.Sum256([]byte(ticket))] = d
	return ticket, nil
}
