// 登录、续期和激活的次数限制，按任务卡 0004 的验收清单逐项核对。
package service

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"log"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// loginLimited 超限时对外的固定结果。
func loginLimited(retry int) gateAnswer {
	return gateAnswer{code: 429, reason: "LOGIN_TOO_FREQUENT", message: "登录太频繁，请稍后再试", retry: strconv.Itoa(retry)}
}

// TestLoginGateWait T1 输错到上限后正确口令也要等，且不再核对口令，到时间恢复。
func TestLoginGateWait(t *testing.T) {
	f := newGateFixture(t)
	secret := f.account(t, "owner")
	require.Equal(t, map[int32]int{401: 10}, f.wrong(t, gateOwnerAddr, "owner", 10))
	before := f.lookups.Load()
	f.advance(5 * time.Minute)
	_, got := f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.Equal(t, loginLimited(600), got)
	require.Equal(t, before, f.lookups.Load())
	// 等满窗口即可登录，不需要人工解锁。
	f.advance(10 * time.Minute)
	out, got := f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.Equal(t, gateAnswer{}, got)
	require.NotEmpty(t, out.AccessToken)
}

// TestLoginGateUnknownAccount T2 存在和不存在的账号，每一次的返回都相同。
func TestLoginGateUnknownAccount(t *testing.T) {
	f := newGateFixture(t)
	f.account(t, "owner")
	sealed := f.seal(t, rand.Text())
	seen := map[string][]gateAnswer{}
	for _, name := range []string{"owner", "nobody"} {
		for range 15 {
			_, got := f.login(t, gateOwnerAddr, name, sealed)
			seen[name] = append(seen[name], got)
		}
	}
	// 前十次、第十一次及以后都逐次相等，包括重试秒数。
	require.Equal(t, seen["owner"], seen["nobody"])
	require.EqualValues(t, 401, seen["nobody"][9].code)
	require.Equal(t, loginLimited(900), seen["nobody"][10])
}

// TestLoginGateSuccessClears T3 登录成功后重新得到完整次数。
func TestLoginGateSuccessClears(t *testing.T) {
	f := newGateFixture(t)
	secret := f.account(t, "owner")
	require.Equal(t, map[int32]int{401: 9}, f.wrong(t, gateOwnerAddr, "owner", 9))
	_, got := f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.Equal(t, gateAnswer{}, got)
	require.Equal(t, map[int32]int{401: 10, 429: 1}, f.wrong(t, gateOwnerAddr, "owner", 11))
}

// TestLoginGateOtherSource 他人在别处输错十次，本人仍能登录；合计五十次才挡。
func TestLoginGateOtherSource(t *testing.T) {
	f := newGateFixture(t)
	secret := f.account(t, "owner")
	require.Equal(t, map[int32]int{401: 10, 429: 5}, f.wrong(t, gateOtherAddr, "owner", 15))
	_, got := f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.Equal(t, gateAnswer{}, got)
	// 再换四个地址凑满合计次数。
	for i := range 4 {
		require.Equal(t, map[int32]int{401: 10}, f.wrong(t, fmt.Sprintf("198.51.100.%d", i+2), "owner", 10))
	}
	_, got = f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.Equal(t, loginLimited(900), got)
}

// TestLoginGateManyNames T4 同一地址换账号反复试，来源合计三百次后受限。
func TestLoginGateManyNames(t *testing.T) {
	f := newGateFixture(t)
	sealed := f.seal(t, rand.Text())
	for i := range 300 {
		_, got := f.login(t, gateOtherAddr, "guess-"+strconv.Itoa(i), sealed)
		require.EqualValues(t, 401, got.code)
	}
	_, got := f.login(t, gateOtherAddr, "guess-next", sealed)
	require.Equal(t, loginLimited(60), got)
	_, got = f.login(t, gateOwnerAddr, "guess-next", sealed)
	require.EqualValues(t, 401, got.code)
}

// TestLoginGateOffice T5 同一出口一分钟内一百人正常登录，全部成功。
func TestLoginGateOffice(t *testing.T) {
	f := newGateFixture(t)
	for i := range 100 {
		name := "staff-" + strconv.Itoa(i)
		secret := f.account(t, name)
		_, got := f.login(t, gateOwnerAddr, name, f.seal(t, secret))
		require.Equal(t, gateAnswer{}, got)
	}
}

// TestLoginGateConcurrent T8 一百个并发错误口令，只有十个真正核对。
func TestLoginGateConcurrent(t *testing.T) {
	f := newGateFixture(t)
	f.account(t, "owner")
	sealed := f.seal(t, rand.Text())
	before := f.lookups.Load()
	codes := make([]int32, 100)
	var group sync.WaitGroup
	// 每个协程只写自己的位置，等待全部结束后再汇总。
	for i := range codes {
		group.Go(func() {
			_, got := f.login(t, gateOwnerAddr, "owner", sealed)
			codes[i] = got.code
		})
	}
	group.Wait()
	counts := map[int32]int{}
	for _, code := range codes {
		counts[code]++
	}
	require.Equal(t, map[int32]int{401: 10, 429: 90}, counts)
	require.EqualValues(t, 10, f.lookups.Load()-before)
}

// TestLoginGateSession T9 三百次内正常续期不受影响，来源受限后已登录的请求照常。
func TestLoginGateSession(t *testing.T) {
	f := newGateFixture(t)
	secret := f.account(t, "owner")
	pair, got := f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.Equal(t, gateAnswer{}, got)
	// 登录占一次，其余二百九十九次续期都成功。
	for range 299 {
		pair, got = f.refresh(t, gateOwnerAddr, pair.RefreshToken)
		require.Equal(t, gateAnswer{}, got)
	}
	_, got = f.refresh(t, gateOwnerAddr, pair.RefreshToken)
	require.Equal(t, loginLimited(60), got)
	// 已登录的请求不经过限速。
	call := &gateCall{token: pair.AccessToken}
	me, err := f.platform.Me(gateContext(t, gateOwnerAddr, call), &api.Empty{})
	require.NoError(t, err)
	require.Equal(t, "owner", me.Username)
	// 被拒绝的续期没有消耗令牌，到时间仍可使用。
	f.advance(time.Minute)
	_, got = f.refresh(t, gateOwnerAddr, pair.RefreshToken)
	require.Equal(t, gateAnswer{}, got)
}

// captureGateLog 把标准日志改写到内存，用例结束后还原。
func captureGateLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf, old := new(bytes.Buffer), log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return buf
}

// TestLoginGateLogs T10 错误、受限和故障日志都不含账号名、口令和来源地址。
func TestLoginGateLogs(t *testing.T) {
	f := newGateFixture(t)
	secret := f.account(t, "private-account-name")
	sealed := f.seal(t, secret)
	buf := captureGateLog(t)
	// 故障、口令错误和受限三种路径各走一遍。
	f.broken.Store(true)
	_, got := f.login(t, gateOwnerAddr, "private-account-name", sealed)
	require.EqualValues(t, 503, got.code)
	require.EqualValues(t, 503, f.consume(t, gateOwnerAddr, "918273645").code)
	f.broken.Store(false)
	require.Equal(t, map[int32]int{401: 10, 429: 1}, f.wrong(t, gateOwnerAddr, "private-account-name", 11))
	for range 11 {
		f.consume(t, gateOwnerAddr, "918273645")
	}
	// 受限必须留痕，但只写规则名。
	require.Contains(t, buf.String(), "PLAT_LOGIN_THROTTLED rule=account")
	for _, private := range []string{"private-account-name", secret, sealed, gateOwnerAddr, "918273645", "synthetic-database-failure"} {
		require.NotContains(t, buf.String(), private)
	}
}

// TestLoginGateDatabaseFailure 数据库故障不计入口令错误。
func TestLoginGateDatabaseFailure(t *testing.T) {
	f := newGateFixture(t)
	secret := f.account(t, "owner")
	f.broken.Store(true)
	require.Equal(t, map[int32]int{503: 60}, f.wrong(t, gateOwnerAddr, "owner", 60))
	f.broken.Store(false)
	require.Equal(t, map[int32]int{401: 9}, f.wrong(t, gateOwnerAddr, "owner", 9))
	_, got := f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.Equal(t, gateAnswer{}, got)
}

// TestLoginGateNoSource 取不到来源时账号规则仍生效，也不会把其他人一起挡住。
func TestLoginGateNoSource(t *testing.T) {
	f := newGateFixture(t)
	require.Equal(t, map[int32]int{401: 10, 429: 290}, f.wrong(t, "", "owner", 300))
	require.Equal(t, map[int32]int{401: 1}, f.wrong(t, "", "colleague", 1))
}

// TestLoginGateMissing 没有装配限速时拒绝，不核对口令。
func TestLoginGateMissing(t *testing.T) {
	f := newGateFixture(t)
	secret := f.account(t, "owner")
	f.platform.gate = nil
	before := f.lookups.Load()
	_, got := f.login(t, gateOwnerAddr, "owner", f.seal(t, secret))
	require.EqualValues(t, 503, got.code)
	_, got = f.refresh(t, gateOwnerAddr, "any")
	require.EqualValues(t, 503, got.code)
	require.EqualValues(t, 503, f.consume(t, gateOwnerAddr, "7").code)
	require.Equal(t, before, f.lookups.Load())
}

// TestActivationGate 同一票据号失败十次后受限，换写法不能另开一份次数。
func TestActivationGate(t *testing.T) {
	f := newGateFixture(t)
	for range 10 {
		require.EqualValues(t, 403, f.consume(t, gateOtherAddr, "7").code)
	}
	// 换来源或换写法仍是同一张票据。
	for _, number := range []string{"7", "+7", "007"} {
		got := f.consume(t, gateOwnerAddr, number)
		require.EqualValues(t, 429, got.code)
		require.Equal(t, "PER_BUSY", got.reason)
		require.Equal(t, "900", got.retry)
	}
	require.EqualValues(t, 403, f.consume(t, gateOtherAddr, "8").code)
	f.advance(15 * time.Minute)
	require.EqualValues(t, 403, f.consume(t, gateOtherAddr, "7").code)
}

// TestActivationGateFailure 激活时的数据库故障不计入票据失败。
func TestActivationGateFailure(t *testing.T) {
	f := newGateFixture(t)
	f.broken.Store(true)
	for range 20 {
		require.EqualValues(t, 503, f.consume(t, gateOwnerAddr, "7").code)
	}
	f.broken.Store(false)
	for range 10 {
		require.EqualValues(t, 403, f.consume(t, gateOwnerAddr, "7").code)
	}
	require.EqualValues(t, 429, f.consume(t, gateOwnerAddr, "7").code)
}

// TestActivationGateSource 激活与登录、续期共用同一份来源合计。
func TestActivationGateSource(t *testing.T) {
	f := newGateFixture(t)
	sealed := f.seal(t, rand.Text())
	for i := range 100 {
		suffix := strconv.Itoa(i + 1)
		_, got := f.login(t, gateOtherAddr, "guess-"+suffix, sealed)
		require.EqualValues(t, 401, got.code)
		_, got = f.refresh(t, gateOtherAddr, "unknown-"+suffix)
		require.EqualValues(t, 401, got.code)
		require.EqualValues(t, 403, f.consume(t, gateOtherAddr, suffix).code)
	}
	// 三类请求各一百次后，下一次激活受来源合计限制。
	got := f.consume(t, gateOtherAddr, "500")
	require.EqualValues(t, 429, got.code)
	require.Equal(t, "60", got.retry)
}
