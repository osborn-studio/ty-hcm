// 进行中的登录只在内存里。这里用可拨动的时钟核对期限、次数、上限和只能取一次。
package agenttoken

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/identity"
)

// desk 一份可以拨动时间的登记。
type desk struct {
	*logins
	at time.Time // 当前时间
}

// newDesk 固定起点，避免依赖本机时间。
func newDesk() *desk {
	d := &desk{at: time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)}
	d.logins = newLogins(func() time.Time { return d.at })
	return d
}

// begin 发起一次登录。
func (d *desk) begin(t *testing.T) Started {
	t.Helper()
	got, err := d.start("模拟电脑", "cli")
	require.NoError(t, err)
	return got
}

// allow 由指定账号允许本人资料。
func (d *desk) allow(user uint32, code, key string) (string, error) {
	g := grant{key: identity.AgentKey{UserID: user}, scopes: []string{"profile:self"}, days: 30}
	return d.decide(decision{user: user, code: code, request: key, content: sha256.Sum256([]byte("允许" + code)), grant: &g})
}

// TestLoginCodes 短码只用约定的字母，凭据足够长，登记里没有凭据原文。
func TestLoginCodes(t *testing.T) {
	d, seen := newDesk(), map[string]bool{}
	for range 200 {
		got := d.begin(t)
		require.Regexp(t, `^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$`, got.UserCode)
		require.Regexp(t, `^oshrm_dev_[A-Za-z0-9_-]{43}$`, got.DeviceCode)
		require.False(t, seen[got.UserCode] || seen[got.DeviceCode])
		seen[got.UserCode], seen[got.DeviceCode] = true, true
		require.NotContains(t, fmt.Sprintf("%+v", d.byDevice), got.DeviceCode)
	}
}

// TestLoginFull 进行中的登录最多一千个，过期以后才腾出位置。
func TestLoginFull(t *testing.T) {
	d := newDesk()
	for range capacity {
		d.begin(t)
	}
	_, err := d.start("模拟电脑", "cli")
	require.Equal(t, 429, faultOf(t, err).Status)
	d.at = d.at.Add(lifetime)
	d.begin(t)
	require.Len(t, d.byDevice, 1)
	require.Len(t, d.byCode, 1)
}

// faultOf 取出给命令行的失败说明。
func faultOf(t *testing.T, err error) *agentaccess.Fault {
	t.Helper()
	var f *agentaccess.Fault
	require.True(t, errors.As(err, &f), "%v", err)
	return f
}

// TestLoginPoll 没点时说还在等，查得太快要等，不认识和过期都按没有登录处理。
func TestLoginPoll(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	_, ready, err := d.take(got.DeviceCode)
	require.True(t, !ready && err == nil)
	// 差一秒是网络抖动，不算太快。
	d.at = d.at.Add(3 * time.Second)
	_, _, err = d.take(got.DeviceCode)
	require.Equal(t, []int{429, 1}, []int{faultOf(t, err).Status, faultOf(t, err).RetryAfter})
	d.at = d.at.Add(time.Second)
	_, ready, err = d.take(got.DeviceCode)
	require.True(t, !ready && err == nil)
	for _, code := range []string{"", "x", got.UserCode, strings.ToUpper(got.DeviceCode)} {
		_, _, err = d.take(code)
		require.ErrorIs(t, err, agentaccess.ErrToken)
	}
}

// TestLoginLate 允许以后没有在期限内取回，同样失效。
func TestLoginLate(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	_, err := d.allow(1, got.UserCode, "k")
	require.NoError(t, err)
	d.at = d.at.Add(lifetime)
	_, _, err = d.take(got.DeviceCode)
	require.ErrorIs(t, err, agentaccess.ErrToken)
}

// TestLoginTakeOnce 允许以后同时来取，只有一个拿到。
func TestLoginTakeOnce(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	_, err := d.allow(1, got.UserCode, "k")
	require.NoError(t, err)
	var wg sync.WaitGroup
	var wins atomic.Int32
	// 二十个请求同时来取。
	for range 20 {
		wg.Go(func() {
			if _, ready, _ := d.take(got.DeviceCode); ready {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), wins.Load())
}

// TestLoginTaken 正在办理和办完以后都不能再取。
func TestLoginTaken(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	_, err := d.allow(1, got.UserCode, "k")
	require.NoError(t, err)
	_, ready, err := d.take(got.DeviceCode)
	require.True(t, ready && err == nil)
	for range 2 {
		d.at = d.at.Add(interval)
		_, _, err = d.take(got.DeviceCode)
		require.ErrorIs(t, err, agentaccess.ErrToken)
		d.finish(got.DeviceCode, nil)
	}
}

// TestLoginFinish 数据库故障可以再取一次，核对不通过以后一直是同一个原因。
func TestLoginFinish(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	_, err := d.allow(1, got.UserCode, "k")
	require.NoError(t, err)
	c, ready, err := d.take(got.DeviceCode)
	require.True(t, ready && err == nil)
	require.Equal(t, []any{"模拟电脑", "cli", 30}, []any{c.device, c.channel, c.grant.days})
	// 没有写成，放回去再取一次。
	d.release(got.DeviceCode)
	d.at = d.at.Add(interval)
	_, ready, err = d.take(got.DeviceCode)
	require.True(t, ready && err == nil)
	d.finish(got.DeviceCode, errTaken)
	for range 2 {
		d.at = d.at.Add(interval)
		_, _, err = d.take(got.DeviceCode)
		require.ErrorIs(t, err, errTaken)
	}
}

// TestLoginDeny 拒绝以后来取的人得到 403，短码不能再用。
func TestLoginDeny(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	out, err := d.decide(decision{user: 1, code: got.UserCode, request: "k"})
	require.NoError(t, err)
	require.Equal(t, Deny, out)
	_, _, err = d.take(got.DeviceCode)
	require.Equal(t, 403, faultOf(t, err).Status)
	_, err = d.allow(1, got.UserCode, "k2")
	require.ErrorIs(t, err, ErrCode)
}

// wrong 每隔一分钟输错一次，都说短码不对。
func (d *desk) wrong(t *testing.T, times int) {
	t.Helper()
	for range times {
		d.at = d.at.Add(time.Minute)
		_, err := d.peek(1, "BBBB-BBBB")
		require.ErrorIs(t, err, ErrCode)
	}
}

// TestLoginGuess 十分钟内输错五次停十分钟，从第五次算起。只影响本人。
func TestLoginGuess(t *testing.T) {
	d := newDesk()
	// 前四次在窗口内累计，过了窗口重新算。
	d.wrong(t, guessLimit-1)
	d.at = d.at.Add(guessWindow)
	right := d.begin(t).UserCode
	d.wrong(t, guessLimit)
	// 停用期间短码对了也不行，别人照常。
	var stop *LimitedError
	_, err := d.peek(1, right)
	require.ErrorAs(t, err, &stop)
	require.Equal(t, guessWindow, stop.Wait)
	_, err = d.peek(2, right)
	require.NoError(t, err)
	d.at = d.at.Add(guessWindow)
	// 停够以后自动恢复。
	_, err = d.peek(1, d.begin(t).UserCode)
	require.NoError(t, err)
}

// TestLoginReplay 同一个人用同一个编号重复提交，结果相同；换了内容就拒绝。
func TestLoginReplay(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	for range 3 {
		out, err := d.allow(1, got.UserCode, "k")
		require.NoError(t, err)
		require.Equal(t, Allow, out)
	}
	out, found, err := d.replay(decision{user: 1, request: "k", content: sha256.Sum256([]byte("允许" + got.UserCode))})
	require.True(t, found && err == nil && out == Allow)
	_, err = d.decide(decision{user: 1, code: got.UserCode, request: "k"})
	require.ErrorIs(t, err, ErrConflict)
	// 别人的编号和新的编号都不算重复。
	_, err = d.allow(2, got.UserCode, "k")
	require.ErrorIs(t, err, ErrCode)
	_, err = d.allow(1, got.UserCode, "k2")
	require.ErrorIs(t, err, ErrCode)
}

// TestLoginReplayGone 短码失效以后不再认，下一次登录时清掉。
func TestLoginReplayGone(t *testing.T) {
	d := newDesk()
	got := d.begin(t)
	_, err := d.allow(1, got.UserCode, "k")
	require.NoError(t, err)
	d.at = d.at.Add(lifetime)
	_, err = d.allow(1, got.UserCode, "k")
	require.ErrorIs(t, err, ErrCode)
	d.begin(t)
	require.Empty(t, d.replays)
}
