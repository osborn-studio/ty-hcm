// 进行中的短码登录。只放内存，凭据只存摘要，重启后失效，重新发起即可。
package agenttoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"sync"
	"time"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/throttle"
)

// 短码登录的固定规则，数值来自接口约定第 3 节。
const (
	lifetime    = 10 * time.Minute       // 短码和凭据的有效时间。
	interval    = 5 * time.Second        // 建议隔多久查一次。
	slack       = time.Second            // 早到一秒以内是网络抖动，不算太快。
	capacity    = 1000                   // 同时进行中的登录上限。
	guessLimit  = 5                      // 同一账号在一个窗口内可以输错的次数。
	guessWindow = 10 * time.Minute       // 输错的累计窗口，也是停用时间。
	letters     = "BCDFGHJKLMNPQRSTVWXZ" // 不会拼成词，也不易看错的二十个字母。
	deviceMark  = "oshrm_dev_"           // 取令牌用的凭据的开头。
)

// 本人的两种决定，也是接口里的写法。
const (
	Allow = "ALLOW" // 允许。
	Deny  = "DENY"  // 拒绝。
)

// phase 一次登录走到哪一步，只能往后走。数据库故障时可以从办理中退回已允许。
type phase int

// 各步的次序。
const (
	waiting phase = iota // 等本人决定。
	allowed              // 已允许，还没取回。
	taking               // 有人正在取回。
	ended                // 已拒绝、已取回或核对没有通过。
)

// grant 本人允许的内容。令牌在取回时才生成。
type grant struct {
	key    identity.AgentKey // 允许时的身份依据
	scopes []string          // 能读哪几项，已排序
	book   int64             // 选定的账套，只选本人资料时为零
	days   int               // 有效天数
}

// login 一次进行中的登录。不存凭据原文。
type login struct {
	code    string             // 短码
	device  string             // 对方自报的电脑名字
	channel string             // cli 或 mcp
	started time.Time          // 发起时间
	expires time.Time          // 失效时间
	polled  time.Time          // 上一次查询的时间
	phase   phase              // 走到哪一步
	grant   grant              // 允许以后才有
	refused *agentaccess.Fault // 结束的原因，已取回时为空
}

// Started 发起登录的结果，只给发起的命令行。
type Started struct {
	DeviceCode string // 取令牌用的凭据
	UserCode   string // 给人核对的短码
}

// answerKey 同一个人的同一次提交。
type answerKey struct {
	user    uint32 // 账号
	request string // 页面给的编号
}

// answer 第一次的结果，保留到短码失效。
type answer struct {
	content [32]byte  // 提交内容的摘要
	result  string    // 当时的决定
	expires time.Time // 保留到什么时候
}

// miss 同一账号的短码输错情况。
type miss struct {
	count int       // 本窗口内的次数
	since time.Time // 窗口从第一次输错算起
	until time.Time // 停到什么时候，没有停时为零值
}

// logins 本进程内全部进行中的登录。
type logins struct {
	now      func() time.Time     // 服务器时间
	mu       sync.Mutex           // 保护下面四项
	byDevice map[[32]byte]*login  // 按凭据摘要
	byCode   map[string]*login    // 按短码
	replays  map[answerKey]answer // 已生效的决定
	misses   map[uint32]miss      // 输错次数
}

// newLogins 每个进程一份。
func newLogins(now func() time.Time) *logins {
	return &logins{now: now, byDevice: map[[32]byte]*login{}, byCode: map[string]*login{}, replays: map[answerKey]answer{}, misses: map[uint32]miss{}}
}

// secret 生成带开头的 32 字节随机凭据。
func secret(mark string) string {
	var raw [32]byte
	rand.Read(raw[:])
	return mark + base64.RawURLEncoding.EncodeToString(raw[:])
}

// shortCode 每个字母等概率。大于 240 的随机数丢弃，避免前几个字母更常见。
func shortCode() string {
	out := make([]byte, 0, 9)
	for len(out) < 9 {
		var b [1]byte
		rand.Read(b[:])
		if int(b[0]) < 256-256%len(letters) {
			out = append(out, letters[int(b[0])%len(letters)])
		}
		// 中间的连接号不是随机的。
		if len(out) == 4 {
			out = append(out, '-')
		}
	}
	return string(out)
}

// start 登记一次新的登录。满了返回太频繁，不挤掉别人的。
func (l *logins) start(device, channel string) (Started, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(now)
	if len(l.byDevice) >= capacity {
		return Started{}, busy(int(interval / time.Second))
	}
	out := Started{DeviceCode: secret(deviceMark), UserCode: shortCode()}
	// 短码撞上正在用的就换一个。
	for l.byCode[out.UserCode] != nil {
		out.UserCode = shortCode()
	}
	row := &login{code: out.UserCode, device: device, channel: channel, started: now, expires: now.Add(lifetime)}
	l.byDevice[sha256.Sum256([]byte(out.DeviceCode))], l.byCode[out.UserCode] = row, row
	return out, nil
}

// prune 只在持锁时调用，清掉过期的登录、决定和输错次数，不另开后台任务。
func (l *logins) prune(now time.Time) {
	for k, row := range l.byDevice {
		if !now.Before(row.expires) {
			delete(l.byDevice, k)
			delete(l.byCode, row.code)
		}
	}
	for k, a := range l.replays {
		if !now.Before(a.expires) {
			delete(l.replays, k)
		}
	}
	// 已经解除并且窗口也过了的才清掉。
	for k, m := range l.misses {
		if !now.Before(m.until) && now.Sub(m.since) >= guessWindow {
			delete(l.misses, k)
		}
	}
}

// find 按凭据找没有过期的登录，只在持锁时调用。
func (l *logins) find(deviceCode string) *login {
	row := l.byDevice[sha256.Sum256([]byte(deviceCode))]
	if row == nil || !l.now().Before(row.expires) {
		return nil
	}
	return row
}

// take 查一次结果。已允许时转为办理中并交出内容，同时来的其他请求都拿不到。
func (l *logins) take(deviceCode string) (login, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	row := l.find(deviceCode)
	if row == nil || row.phase == taking {
		return login{}, false, agentaccess.ErrToken
	}
	if early := interval - slack - l.now().Sub(row.polled); early > 0 {
		return login{}, false, busy(throttle.Seconds(early))
	}
	row.polled = l.now()
	// 只有这里能把已允许改成办理中。
	switch {
	case row.phase == allowed:
		row.phase = taking
		return *row, true, nil
	case row.phase == waiting:
		return login{}, false, nil
	case row.refused != nil:
		return login{}, false, row.refused
	}
	return login{}, false, agentaccess.ErrToken
}

// finish 取回办完。没有原因表示令牌已经交出，以后再来都按没有登录处理。
func (l *logins) finish(deviceCode string, refused *agentaccess.Fault) {
	l.settle(deviceCode, ended, refused)
}

// release 数据库没有写成时退回，下次还能再取。
func (l *logins) release(deviceCode string) { l.settle(deviceCode, allowed, nil) }

// settle 只改正在办理的那一次。
func (l *logins) settle(deviceCode string, next phase, refused *agentaccess.Fault) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if row := l.find(deviceCode); row != nil && row.phase == taking {
		row.phase, row.refused = next, refused
	}
}
