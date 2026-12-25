// 人事安全日志的受控出口：整行 JSON 只写给当前采集器，不回退到任何其他出口。
package perlog

import (
	"encoding/json"
	"log"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// sinkMu 保护未提供并发保证的采集器，一次只允许一条完整记录。
var sinkMu sync.Mutex

// maxStack 是安全位置栈保留的最大层数。
const maxStack = 16

// locationPattern 限定安全位置只含文件基名和行号，不含目录、参数及地址。
var locationPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+\.go:[1-9][0-9]*$`)

// pkgPrefix 是本包函数名的公共前缀，用于从位置栈中剔除采集自身的帧。
var pkgPrefix = reflect.TypeOf(traceKey{}).PkgPath() + "."

// selfSpot 是本包采集函数自身的安全位置，调用方位置全部不可用时用它保证异常记录可定位。
var selfSpot = func() string {
	_, file, line, _ := runtime.Caller(0)
	return filepath.Base(file) + ":" + strconv.Itoa(line)
}()

// guard 运行一次采集，把其中的错误和 panic 统一收敛为固定安全错误。
// 采集器的原错误和异常值不出现在返回结果里，也不改投任何备用出口。
func guard(run func() error) (err error) {
	// 采集器或外部异常值的 panic 不穿透。
	defer func() {
		if recover() != nil {
			err = errSink
		}
	}()
	// 内部任何一步失败都只对外表现为这一种固定错误。
	err = run()
	if err != nil {
		err = errSink
	}
	return err
}

// emit 把一条白名单记录编码成整行 JSON，不经日志前缀直接写给当前采集器。
func emit(e entry) error {
	// 封闭字段只含固定字符集，编码失败同样视为未被接收。
	line, err := json.Marshal(e)
	if err != nil {
		return errSink
	}
	// 整行补换行后只写一次，采集器报错或短写都视为失败。
	sinkMu.Lock()
	defer sinkMu.Unlock()
	n, err := log.Writer().Write(append(line, '\n'))
	if err != nil || n != len(line)+1 {
		return errSink
	}
	return nil
}

// safeStack 采集调用方的无参安全位置栈，剔除本包内部帧，最多保留 maxStack 层。
func safeStack() []string {
	// 预留本包内部帧的位置，再按实际深度截断。
	pcs := make([]uintptr, 2*maxStack)
	pcs = pcs[:runtime.Callers(1, pcs)]
	// 逐帧只保留调用方的“文件基名:行号”。
	frames, stack := runtime.CallersFrames(pcs), make([]string, 0, maxStack)
	for len(stack) < maxStack {
		frame, more := frames.Next()
		// 本包自身的帧不进栈，其余帧经安全形态校验后保留。
		if spot := location(frame); !strings.HasPrefix(frame.Function, pkgPrefix) && spot != "" {
			stack = append(stack, spot)
		}
		// 到达栈底即停止。
		if !more {
			break
		}
	}
	return stack
}

// location 把栈帧转成“文件基名:行号”，不符合安全形态时返回空串。
func location(frame runtime.Frame) string {
	// 只取基名，目录、绝对路径和函数名都不进入记录。
	spot := filepath.Base(frame.File) + ":" + strconv.Itoa(frame.Line)
	// 文件名含其他字符或行号无效时丢弃该帧。
	if !locationPattern.MatchString(spot) {
		return ""
	}
	return spot
}
