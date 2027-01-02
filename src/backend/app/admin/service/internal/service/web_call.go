// 飞书登录、AI 接入和密码三类网页接口的共同外层：接住中断、换算错误、写一行运行日志。
package service

import (
	"errors"
	"log"
	"runtime/debug"
	"time"
)

// errWebPanic 处理中断，文字即日志中的原因。
var errWebPanic = errors.New("panic")

// webCall 一类接口的日志写法和错误换算。
type webCall struct {
	name   string                      // 运行日志的标签。
	broken string                      // 处理中断时的日志标签。
	action string                      // 动作。
	settle func(error) (error, string) // 换成对外错误，并给出可以写日志的原因。
}

// webOutcome 返回里带有结果的接口，日志据此区分，例如飞书的已登录和去绑定。
type webOutcome interface{ GetOutcome() string }

// runWeb 执行一次办理。日志只有动作、结果和耗时，没有请求内容。
func runWeb[T any](c webCall, run func() (T, error)) (out T, err error) {
	start, result := time.Now(), "OK"
	defer func() {
		// 框架的恢复处理会把整个请求写进日志，里面有登录码、短码或密码，所以在这里先接住。
		if r := recover(); r != nil {
			log.Printf("%s action=%s type=%T\n%s", c.broken, c.action, r, debug.Stack())
			out, result = *new(T), errWebPanic.Error()
			err, _ = c.settle(errWebPanic)
		}
		log.Printf("%s action=%s result=%s cost=%dms", c.name, c.action, result, time.Since(start).Milliseconds())
	}()
	// 失败时不返回任何半成品。
	if out, err = run(); err != nil {
		err, result = c.settle(err)
		return *new(T), err
	}
	if o, ok := any(out).(webOutcome); ok {
		result = o.GetOutcome()
	}
	return out, nil
}
