// 一次性校验值和绑定页凭据只放在内存里，服务重启后全部作废。
package feishu

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

const (
	stateLife  = 10 * time.Minute // 校验值有效期。
	ticketLife = 5 * time.Minute  // 绑定页凭据有效期。
	ticketUses = 5                // 一张凭据可以核对口令的次数。
	storeLimit = 5000             // 两类内容各自的上限，超出拒绝新的。
)

// 存放类错误的文字即日志中的原因。
var (
	ErrFull   = errors.New("full")   // 存放已满。
	ErrState  = errors.New("state")  // 校验值不存在、过期、用过或与发起的页面不符。
	ErrTicket = errors.New("ticket") // 绑定页凭据不存在、过期或次数用完。
)

// attempt 一次已经开始的登录。摘要为空表示客户端方式。
type attempt struct {
	challenge string // 浏览器方式登记的 S256 摘要。
}

// unbound 一张绑定页凭据对应的飞书身份。
type unbound struct {
	openID string // 飞书已经确认的编号，不取自页面。
	left   int    // 剩余口令次数。
}

// held 带期限的一条内容，只记摘要，不记原文。
type held[T any] struct {
	digest [32]byte  // 原文的摘要。
	until  time.Time // 到期时刻。
	value  T         // 内容。
}

// vault 有期限、有上限的内存存放，两类内容共用。
type vault[T any] struct {
	mu    sync.Mutex
	now   func() time.Time      // 服务器时间。
	life  time.Duration         // 有效期。
	items map[[32]byte]*held[T] // 按摘要索引。
}

// newVault 建立一份空的存放。
func newVault[T any](life time.Duration) *vault[T] {
	return &vault[T]{now: time.Now, life: life, items: make(map[[32]byte]*held[T])}
}

// opaque 生成 32 字节随机数的文本形式。
func opaque() string {
	var raw [32]byte
	_, _ = rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

// put 存入内容并返回原文，原文只在这里出现一次。已满时拒绝，不挤掉别人正在用的。
func (v *vault[T]) put(value T) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	// 先清掉过期的，再判断是否已满。
	for k, item := range v.items {
		if !now.Before(item.until) {
			delete(v.items, k)
		}
	}
	if len(v.items) >= storeLimit {
		return "", ErrFull
	}
	text := opaque()
	k := sha256.Sum256([]byte(text))
	v.items[k] = &held[T]{digest: k, until: now.Add(v.life), value: value}
	return text, nil
}

// use 在锁内处理一条有效内容。处理函数返回真时保留，返回假时删除。
func (v *vault[T]) use(text string, fn func(*T) bool) bool {
	k := sha256.Sum256([]byte(text))
	v.mu.Lock()
	defer v.mu.Unlock()
	item := v.items[k]
	// 查找已按摘要进行，再用固定时间比较确认一次。
	if item == nil || subtle.ConstantTimeCompare(item.digest[:], k[:]) != 1 || !v.now().Before(item.until) {
		return false
	}
	if !fn(&item.value) {
		delete(v.items, k)
	}
	return true
}
