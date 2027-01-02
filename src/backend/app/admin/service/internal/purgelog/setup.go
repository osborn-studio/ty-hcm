// 首次启用和修复只由人执行命令触发，运行中的服务不调用这里。
package purgelog

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"time"
)

// Create 首次启用。记录和尾标只要留下一点痕迹就不是首次。
func (s *Store) Create(ctx context.Context, tenant int64) (*Log, error) {
	lock, err := s.hold(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if err = s.firstUse(tenant); err == nil {
		var l *Log
		if l, err = s.load(tenant); err == nil {
			l.lock = lock
			return l, nil
		}
	}
	return nil, errors.Join(err, lock.Close())
}

// firstUse 两个文件都没有时写首行。只差尾标且只有首行时，是上次启用中断，补完即可。
func (s *Store) firstUse(tenant int64) error {
	_, err := s.load(tenant)
	if err == nil {
		return ErrExists
	}
	if errors.Is(err, ErrAbsent) {
		return s.writeFirst(tenant)
	}
	if !errors.Is(err, ErrLost) {
		return err
	}
	return s.finishFirst(tenant)
}

// writeFirst 首行写完整后才改成正式名，不会留下半条首行。
func (s *Store) writeFirst(tenant int64) error {
	row := line{No: 1, Kind: kindOpen, Tenant: tenant, Mark: rand.Text(), At: time.Now().UTC().Truncate(time.Second)}
	body, sum, err := row.seal()
	if err != nil {
		return err
	}
	if err = s.replace(tenant, "journal", body); err != nil {
		return err
	}
	return s.writeHead(tenant, head{No: 1, Sum: sum})
}

// finishFirst 尾标还在或已有事件时都是丢失，不能补。
func (s *Store) finishFirst(tenant int64) error {
	if _, err := s.readHead(tenant); !errors.Is(err, os.ErrNotExist) {
		return ErrLost
	}
	f, err := openPrivate(s.path(tenant, "journal"))
	if err != nil {
		return ErrLost
	}
	l, err := s.verified(f, tenant)
	if err = errors.Join(err, f.Close()); err != nil || l.view.no != 1 {
		return ErrLost
	}
	return s.writeHead(tenant, head{No: 1, Sum: l.view.sum})
}

// Repair 只处理末尾半条。原字节另存后截掉，返回另存的文件名。没有残缺时返回空。
func (s *Store) Repair(ctx context.Context, tenant int64) (string, error) {
	lock, err := s.hold(ctx, tenant)
	if err != nil {
		return "", err
	}
	name, err := s.trim(tenant)
	return name, errors.Join(err, lock.Close())
}

// trim 先证明尾标没有指向半条，再动文件。
func (s *Store) trim(tenant int64) (string, error) {
	l, err := s.load(tenant)
	if err == nil {
		return "", l.file.Close()
	}
	if !errors.Is(err, ErrTorn) {
		return "", err
	}
	return s.trimTorn(tenant)
}

// trimTorn 完整部分核对无误才截掉半条。
func (s *Store) trimTorn(tenant int64) (string, error) {
	raw, err := os.ReadFile(s.path(tenant, "journal"))
	if err != nil {
		return "", ErrPrivate
	}
	whole := raw[:bytes.LastIndexByte(raw, '\n')+1]
	// 完整部分必须自成一份合法记录，且包含尾标所指的行。
	v, err := replay(tenant, whole)
	if err != nil {
		return "", err
	}
	mark, headErr := s.readHead(tenant)
	if err = v.covers(mark, headErr); err != nil {
		return "", err
	}
	return s.cut(tenant, whole, raw[len(whole):])
}

// cut 残缺字节先落盘留存，再截短原文件。
func (s *Store) cut(tenant int64, whole, torn []byte) (string, error) {
	kind := fmt.Sprintf("torn-%d", time.Now().UnixNano())
	if err := s.replace(tenant, kind, torn); err != nil {
		return "", err
	}
	f, err := openPrivate(s.path(tenant, "journal"))
	if err != nil {
		return "", err
	}
	if err = errors.Join(f.Truncate(int64(len(whole))), f.Sync(), f.Close()); err != nil {
		return "", ErrWrite
	}
	return fmt.Sprintf("tenant-%d.%s", tenant, kind), nil
}
