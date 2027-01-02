// 校验值和绑定页凭据只在本进程内有效，一次性、有期限、有上限，只存摘要。
package feishu

import (
	"crypto/rand"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
)

// clock 可推进的时钟。
type clock struct{ elapsed atomic.Int64 }

// now 返回推进后的时刻。
func (c *clock) now() time.Time {
	return time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC).Add(time.Duration(c.elapsed.Load()))
}

// add 推进时钟。
func (c *clock) add(d time.Duration) { c.elapsed.Add(int64(d)) }

// timed 建立使用测试时钟的登录状态。
func timed(t *testing.T) (*Login, *clock) {
	t.Helper()
	s, c := feishutest.New(t), &clock{}
	l := New(nil, testConfig(s), s)
	l.states.now, l.tickets.now = c.now, c.now
	return l, c
}

// browser 生成一组浏览器方式的原文和摘要。
func browser() (string, string) {
	verifier := rand.Text() + rand.Text()
	return verifier, challengeFor(verifier)
}

// TestBeginClient 客户端方式只发校验值，不给授权地址。
func TestBeginClient(t *testing.T) {
	l, _ := timed(t)
	got, err := l.Begin(ModeClient, "")
	require.NoError(t, err)
	require.Len(t, got.State, 43)
	require.Equal(t, 10*time.Minute, got.Life)
	require.Empty(t, got.AuthorizeURL)
}

// TestBeginBrowser 授权地址完全由服务器拼接，回调地址来自配置。
func TestBeginBrowser(t *testing.T) {
	l, _ := timed(t)
	_, challenge := browser()
	got, err := l.Begin(ModeBrowser, challenge)
	require.NoError(t, err)
	u, err := url.Parse(got.AuthorizeURL)
	require.NoError(t, err)
	require.Equal(t, "https://accounts.feishu.cn/open-apis/authen/v1/authorize", u.Scheme+"://"+u.Host+u.Path)
	require.Equal(t, url.Values{"client_id": {feishutest.AppID}, "response_type": {"code"}, "state": {got.State}, "code_challenge": {challenge},
		"code_challenge_method": {"S256"}, "redirect_uri": {"https://hr.example.com/feishu/callback"}}, u.Query())
}

// TestBeginInvalid 方式不认识、摘要缺失或格式不对时不发校验值。
func TestBeginInvalid(t *testing.T) {
	l, _ := timed(t)
	_, challenge := browser()
	for _, row := range [][2]string{{"", ""}, {"client", ""}, {"OTHER", challenge}, {ModeClient, challenge}, {ModeBrowser, ""},
		{ModeBrowser, challenge[1:]}, {ModeBrowser, challenge + "A"}, {ModeBrowser, strings.Repeat("=", 43)}, {ModeBrowser, strings.Repeat("+", 43)}} {
		_, err := l.Begin(row[0], row[1])
		require.ErrorIs(t, err, ErrInvalid, row)
	}
}

// TestStateOnce 校验值只能用一次。
func TestStateOnce(t *testing.T) {
	l, _ := timed(t)
	verifier, challenge := browser()
	for _, row := range [][3]string{{ModeClient, "", ""}, {ModeBrowser, challenge, verifier}} {
		got, err := l.Begin(row[0], row[1])
		require.NoError(t, err)
		require.NoError(t, l.Confirm(got.State, row[2]))
		require.ErrorIs(t, l.Confirm(got.State, row[2]), ErrState)
	}
}

// TestStateExpiry 满 10 分钟即失效，之前仍可用。
func TestStateExpiry(t *testing.T) {
	l, c := timed(t)
	early, err := l.Begin(ModeClient, "")
	require.NoError(t, err)
	late, err := l.Begin(ModeClient, "")
	require.NoError(t, err)
	c.add(10*time.Minute - time.Nanosecond)
	require.NoError(t, l.Confirm(early.State, ""))
	c.add(time.Nanosecond)
	require.ErrorIs(t, l.Confirm(late.State, ""), ErrState)
}

// TestStateForged 伪造、为空和改动一位的校验值都不认。
func TestStateForged(t *testing.T) {
	l, _ := timed(t)
	got, err := l.Begin(ModeClient, "")
	require.NoError(t, err)
	for _, state := range []string{"", opaque(), got.State[1:], got.State + "A", strings.ToLower(got.State)} {
		require.ErrorIs(t, l.Confirm(state, ""), ErrState)
	}
	require.NoError(t, l.Confirm(got.State, ""))
}

// TestStateOtherBrowser 换浏览器拿不到本标签页的原文，校验值随之作废，不能再猜。
func TestStateOtherBrowser(t *testing.T) {
	l, _ := timed(t)
	verifier, challenge := browser()
	other, _ := browser()
	for _, guess := range []string{"", other, challenge, verifier + "A"} {
		got, err := l.Begin(ModeBrowser, challenge)
		require.NoError(t, err)
		require.ErrorIs(t, l.Confirm(got.State, guess), ErrState, guess)
		require.ErrorIs(t, l.Confirm(got.State, verifier), ErrState)
	}
	// 客户端方式没有登记摘要，带原文同样视为不符。
	got, err := l.Begin(ModeClient, "")
	require.NoError(t, err)
	require.ErrorIs(t, l.Confirm(got.State, verifier), ErrState)
}

// TestStateRestart 重启后旧校验值和旧绑定页凭据都作废。
func TestStateRestart(t *testing.T) {
	before, _ := timed(t)
	after, _ := timed(t)
	got, err := before.Begin(ModeClient, "")
	require.NoError(t, err)
	page, err := before.Page("ou_example")
	require.NoError(t, err)
	require.ErrorIs(t, after.Confirm(got.State, ""), ErrState)
	_, _, err = after.Attempt(page.Ticket)
	require.ErrorIs(t, err, ErrTicket)
}

// TestStoreLimit 存满 5000 个后拒绝新的，到期腾出位置后恢复。
func TestStoreLimit(t *testing.T) {
	l, c := timed(t)
	for range 5000 {
		_, err := l.Begin(ModeClient, "")
		require.NoError(t, err)
		_, err = l.Page("ou_example")
		require.NoError(t, err)
	}
	_, err := l.Begin(ModeClient, "")
	require.ErrorIs(t, err, ErrFull)
	_, err = l.Page("ou_example")
	require.ErrorIs(t, err, ErrFull)
	// 绑定页凭据 5 分钟到期，校验值 10 分钟到期，各自腾出位置。
	c.add(5 * time.Minute)
	_, err = l.Page("ou_example")
	require.NoError(t, err)
	_, err = l.Begin(ModeClient, "")
	require.ErrorIs(t, err, ErrFull)
	c.add(5 * time.Minute)
	_, err = l.Begin(ModeClient, "")
	require.NoError(t, err)
}

// TestStoreConcurrent 同一校验值并发提交只有一次通过，同一凭据并发最多五次。
func TestStoreConcurrent(t *testing.T) {
	l, _ := timed(t)
	got, err := l.Begin(ModeClient, "")
	require.NoError(t, err)
	page, err := l.Page("ou_example")
	require.NoError(t, err)
	// 两类凭据同时抢，互不影响。
	var wg sync.WaitGroup
	var states, tries atomic.Int64
	for range 50 {
		wg.Go(func() {
			if l.Confirm(got.State, "") == nil {
				states.Add(1)
			}
			if _, _, e := l.Attempt(page.Ticket); e == nil {
				tries.Add(1)
			}
		})
	}
	wg.Wait()
	// 50 次并发里只放行规定次数。
	require.EqualValues(t, 1, states.Load())
	require.EqualValues(t, 5, tries.Load())
}

// TestTicketAttempts 每次占用一次机会，用完作废，退回后可以再用。
func TestTicketAttempts(t *testing.T) {
	l, _ := timed(t)
	page, err := l.Page("ou_example")
	require.NoError(t, err)
	require.Len(t, page.Ticket, 43)
	require.Equal(t, 5, page.Left)
	require.Equal(t, 5*time.Minute, page.Life)
	// 剩余次数从 4 数到 0。
	for left := 4; left >= 0; left-- {
		openID, got, e := l.Attempt(page.Ticket)
		require.NoError(t, e)
		require.Equal(t, "ou_example", openID)
		require.Equal(t, left, got)
	}
	_, _, err = l.Attempt(page.Ticket)
	require.ErrorIs(t, err, ErrTicket)
	// 依赖故障没有得出口令结论，退回后仍可继续。
	l.Return(page.Ticket)
	_, left, err := l.Attempt(page.Ticket)
	require.NoError(t, err)
	require.Zero(t, left)
}

// TestTicketExpiry 满 5 分钟失效，主动作废后立即失效，退回不能让作废的凭据复活。
func TestTicketExpiry(t *testing.T) {
	l, c := timed(t)
	page, err := l.Page("ou_example")
	require.NoError(t, err)
	c.add(5*time.Minute - time.Nanosecond)
	_, _, err = l.Attempt(page.Ticket)
	require.NoError(t, err)
	c.add(time.Nanosecond)
	_, _, err = l.Attempt(page.Ticket)
	require.ErrorIs(t, err, ErrTicket)
	// 主动作废与到期效果相同。
	next, err := l.Page("ou_example")
	require.NoError(t, err)
	l.Void(next.Ticket)
	l.Return(next.Ticket)
	_, _, err = l.Attempt(next.Ticket)
	require.ErrorIs(t, err, ErrTicket)
}

// TestStoreDigest 内存里只有摘要，没有校验值和凭据原文。
func TestStoreDigest(t *testing.T) {
	l, _ := timed(t)
	got, err := l.Begin(ModeClient, "")
	require.NoError(t, err)
	page, err := l.Page("ou_example")
	require.NoError(t, err)
	// 逐条展开键和内容，直接打印整张表只会得到指针地址。
	dump := ""
	for k, item := range l.states.items {
		dump += fmt.Sprintf("%s %+v\n", k[:], *item)
	}
	for k, item := range l.tickets.items {
		dump += fmt.Sprintf("%s %+v\n", k[:], *item)
	}
	// 能查到飞书编号说明展开有效；原文只留开头一段也算泄露。
	require.Contains(t, dump, "ou_example")
	require.NotContains(t, dump, got.State[:16])
	require.NotContains(t, dump, page.Ticket[:16])
}
