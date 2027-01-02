// 目录、文件锁和尾标。目录须单独挂载，不随数据库和材料一起备份或退回。
package purgelog

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockWait 等锁上限。取锁时可能已持有数据库行锁，不能无限等。
const lockWait = 5 * time.Second

// Store 一个部署的记录目录。
type Store struct {
	dir string // 绝对路径
}

// head 尾标记录已落盘的最后一行，用来发现整行丢失。
type head struct {
	No  int64  `json:"no"`  // 行号
	Sum string `json:"sum"` // 校验值
}

// Open 目录必须已由部署人建好，只允许服务账号读写，程序不代建。
func Open(dir string) (*Store, error) {
	if !filepath.IsAbs(dir) {
		return nil, ErrPrivate
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, ErrPrivate
	}
	return &Store{dir: dir}, nil
}

// path 文件名只由企业编号决定。
func (s *Store) path(tenant int64, kind string) string {
	return filepath.Join(s.dir, fmt.Sprintf("tenant-%d.%s", tenant, kind))
}

// hold 取得企业的独占锁，进程退出时由系统放开。
func (s *Store) hold(ctx context.Context, tenant int64) (*os.File, error) {
	if tenant <= 0 {
		return nil, ErrEvent
	}
	f, err := os.OpenFile(s.path(tenant, "lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, ErrPrivate
	}
	// 调用方没有时限时也不会一直等。
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	if err = waitLock(ctx, f); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// waitLock 短间隔重试，到时限就退出，不带锁继续。
func waitLock(ctx context.Context, f *os.File) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		// 只有被别人占用才重试，其他错误说明文件不可用。
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return ErrPrivate
		}
		select {
		case <-ctx.Done():
			return ErrBusy
		case <-tick.C:
		}
	}
}

// Lock 取锁并从首行核到尾行，核不过就放锁返回错误，不改任何文件。
func (s *Store) Lock(ctx context.Context, tenant int64) (*Log, error) {
	lock, err := s.hold(ctx, tenant)
	if err != nil {
		return nil, err
	}
	// 持锁后才读，读到的就是最新内容。
	l, err := s.load(tenant)
	if err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	l.lock = lock
	return l, nil
}

// load 记录和尾标都在才算启用过，只剩一个就是丢失。
func (s *Store) load(tenant int64) (*Log, error) {
	mark, headErr := s.readHead(tenant)
	f, err := openPrivate(s.path(tenant, "journal"))
	if errors.Is(err, os.ErrNotExist) {
		if errors.Is(headErr, os.ErrNotExist) {
			return nil, ErrAbsent
		}
		return nil, ErrLost
	}
	if err != nil {
		return nil, err
	}
	l, err := s.verified(f, tenant)
	// 尾标缺失或指向不存在的行，都说明已确认内容不全。
	if err == nil {
		err = l.view.covers(mark, headErr)
	}
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return l, nil
}

// verified 读出整份内容并重放。
func (s *Store) verified(f *os.File, tenant int64) (*Log, error) {
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, ErrPrivate
	}
	v, err := replay(tenant, raw)
	if err != nil {
		return nil, err
	}
	return &Log{store: s, file: f, size: int64(len(raw)), view: v}, nil
}

// openPrivate 只打开本人可读写的普通文件，不跟随链接。
func openPrivate(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, ErrPrivate
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.Join(ErrPrivate, f.Close())
	}
	return f, nil
}

// readHead 读取尾标，不存在时原样返回以便区分首次启用。
func (s *Store) readHead(tenant int64) (head, error) {
	f, err := openPrivate(s.path(tenant, "head"))
	if err != nil {
		return head{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4096))
	if err = errors.Join(err, f.Close()); err != nil {
		return head{}, ErrPrivate
	}
	// 尾标内容不完整时不能当作没有尾标。
	var h head
	if json.Unmarshal(raw, &h, json.RejectUnknownMembers(true)) != nil || h.No <= 0 || h.Sum == "" {
		return head{}, ErrBroken
	}
	return h, nil
}

// writeHead 先写临时文件再改名，断电时只会留下新旧两份中的一份。
func (s *Store) writeHead(tenant int64, h head) error {
	raw, err := json.Marshal(h)
	if err != nil {
		return ErrWrite
	}
	return s.replace(tenant, "head", raw)
}

// replace 内容落盘后才改名，改名后再让目录落盘。
func (s *Store) replace(tenant int64, kind string, raw []byte) error {
	temp := s.path(tenant, kind+".new")
	f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return ErrWrite
	}
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return ErrWrite
	}
	// 改名是一步完成的，不会读到半份。
	if os.Rename(temp, s.path(tenant, kind)) != nil {
		return ErrWrite
	}
	return s.syncDir()
}

// syncDir 新建、改名后目录项也要落盘。
func (s *Store) syncDir() error {
	d, err := os.Open(s.dir)
	if err != nil {
		return ErrWrite
	}
	if errors.Join(d.Sync(), d.Close()) != nil {
		return ErrWrite
	}
	return nil
}
