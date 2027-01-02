// 本人在网页上核对短码和作决定。输错次数、重复提交和短码状态在同一把锁里判断。
package agenttoken

import (
	"time"
)

// decision 一次提交。没有允许的内容就是拒绝。
type decision struct {
	user    uint32   // 本人账号
	code    string   // 短码
	request string   // 页面给的编号，防重复提交
	content [32]byte // 提交内容的摘要
	grant   *grant   // 允许的内容，拒绝时为空
}

// peek 看短码对应的登录。输错会计次，次数满了停用一段时间。
func (l *logins) peek(user uint32, code string) (login, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if wait := l.misses[user].until.Sub(now); wait > 0 {
		return login{}, &LimitedError{Wait: wait}
	}
	row := l.open(code)
	if row == nil {
		l.missed(user, now)
		return login{}, ErrCode
	}
	return *row, nil
}

// open 还在等本人决定的登录，只在持锁时调用。过期和已处理的都当作不存在。
func (l *logins) open(code string) *login {
	row := l.byCode[code]
	if row == nil || row.phase != waiting || !l.now().Before(row.expires) {
		return nil
	}
	return row
}

// missed 记一次输错。满五次从这一刻起停用，之后重新累计。
func (l *logins) missed(user uint32, now time.Time) {
	m := l.misses[user]
	if now.Sub(m.since) >= guessWindow {
		m = miss{since: now}
	}
	m.count++
	if m.count >= guessLimit {
		m = miss{until: now.Add(guessWindow)}
	}
	l.misses[user] = m
}

// replay 查是不是重复提交。同样的内容返回第一次的结果，内容不同则拒绝。
func (l *logins) replay(d decision) (string, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.repeated(d)
}

// repeated 只在持锁时调用。短码失效以后不再保留。
func (l *logins) repeated(d decision) (string, bool, error) {
	a, ok := l.replays[answerKey{d.user, d.request}]
	if !ok || !l.now().Before(a.expires) {
		return "", false, nil
	}
	if a.content != d.content {
		return "", true, ErrConflict
	}
	return a.result, true, nil
}

// decide 让决定生效。两个页面同时提交时，先到的算数，后到的按短码已处理回答。
func (l *logins) decide(d decision) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if result, found, err := l.repeated(d); found || err != nil {
		return result, err
	}
	row := l.open(d.code)
	// 前面已经核对过短码，这里没有了说明刚被处理，不算输错。
	if row == nil {
		return "", ErrCode
	}
	result := Deny
	row.phase, row.refused = ended, errDenied
	if d.grant != nil {
		result = Allow
		row.phase, row.refused, row.grant = allowed, nil, *d.grant
	}
	l.replays[answerKey{d.user, d.request}] = answer{content: d.content, result: result, expires: row.expires}
	return result, nil
}
