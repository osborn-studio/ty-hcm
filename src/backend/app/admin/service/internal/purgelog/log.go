// 持锁期间的一份企业记录。每次写入都先过重放规则，再落盘，最后才改内存。
package purgelog

import (
	"errors"
	"os"
	"time"
)

// Log 一个企业的记录，从取锁到关闭只有本方可写。
type Log struct {
	store *Store   // 所在目录
	lock  *os.File // 独占锁
	file  *os.File // 记录文件
	size  int64    // 已核实的字节数
	view  *view    // 当前结论
	fault error    // 写入失败后不再继续
}

// Mark 本份记录的编号，与数据库中的登记核对。
func (l *Log) Mark() string { return l.view.mark }

// Water 当前水位，包含本次未定的事件。
func (l *Log) Water() int64 { return l.view.water }

// Tail 最后一行的行号和校验值，供保管人和另存的记录核对。
func (l *Log) Tail() (int64, string) { return l.view.no, l.view.sum }

// Pending 数据库是否提交还没有结论的事件。
func (l *Log) Pending() []Event { return l.view.pick(pending) }

// Active 已生效和本次未定的事件，不含退回和作废的。
func (l *Log) Active() []Event { return l.view.pick(kept, pending) }

// Append 写入一条未定事件，水位必须恰好加一。
func (l *Log) Append(e Event) error { return l.write(line{Kind: kindEvent, Event: &e}) }

// Keep 数据库已提交，未定事件一起生效。
func (l *Log) Keep() error { return l.write(line{Kind: kindKeep}) }

// Void 数据库已回滚，未定事件留痕并退回水位。
func (l *Log) Void() error { return l.write(line{Kind: kindVoid}) }

// Undo 恢复旧库后作废指定水位的事件，水位不退回。
func (l *Log) Undo(waters []int64) error {
	if len(waters) == 0 {
		return nil
	}
	return l.write(line{Kind: kindUndo, Waters: waters})
}

// write 先在副本上核规则，落盘成功才采用新结论。
func (l *Log) write(row line) error {
	if l.fault != nil {
		return l.fault
	}
	row.No, row.Tenant, row.Prev, row.At = l.view.no+1, l.view.tenant, l.view.sum, time.Now().UTC().Truncate(time.Second)
	body, sum, err := row.seal()
	if err != nil {
		return err
	}
	row.Sum = sum
	// 规则不符时文件和内存都不变。
	next := l.view.clone()
	if err = next.apply(row); err != nil {
		return err
	}
	if err = l.store.append(l, body); err != nil {
		l.fault = err
		return err
	}
	l.view = next
	// 记录已落盘。尾标只用于发现丢失，写不进去同样停下。
	return l.advance()
}

// advance 尾标跟到最后一行。
func (l *Log) advance() error {
	if err := l.store.writeHead(l.view.tenant, head{No: l.view.no, Sum: l.view.sum}); err != nil {
		l.fault = err
		return err
	}
	return nil
}

// append 一次写完整行并落盘。失败时截回原长度，截不回就留给下次按半条识别。
func (s *Store) append(l *Log, body []byte) error {
	n, err := l.file.Write(body)
	if err == nil && n == len(body) {
		err = l.file.Sync()
	}
	if err != nil || n != len(body) {
		// 本行从未被确认过，退回原长度不会丢已确认的内容。
		if l.file.Truncate(l.size) == nil {
			_ = l.file.Sync()
		}
		return ErrWrite
	}
	l.size += int64(len(body))
	return nil
}

// Close 放开文件和锁，可以重复调用。
func (l *Log) Close() error {
	if l.lock == nil {
		return nil
	}
	err := errors.Join(l.file.Close(), l.lock.Close())
	l.lock = nil
	l.fault = ErrBusy
	return err
}
