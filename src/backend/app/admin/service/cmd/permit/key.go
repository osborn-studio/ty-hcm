// 私钥只从权限 600 的普通文件读取。报错不带路径，因为有人可能误把私钥写在参数里。
package main

import (
	"bytes"
	// 只认 Ed25519，与安装程序的验签算法相同。
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
)

var (
	errKeyFile    = errors.New("私钥文件必须是普通文件，权限必须是 600")
	errKeyContent = errors.New("私钥文件里必须只有一份 PKCS#8 格式的 Ed25519 私钥")
)

// readKey 先核对文件，再解析内容。
func readKey(path string) (ed25519.PrivateKey, error) {
	f, err := openKey(path)
	if err != nil {
		return nil, err
	}
	// 只读文件，关闭失败不影响内容。
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxRecord+1))
	// 用完就清掉内存里的原文。
	defer clear(raw)
	if err != nil || len(raw) > maxRecord {
		return nil, errKeyContent
	}
	return parseKey(raw)
}

// openKey 不跟随符号链接，打开后再确认还是刚才检查的那个文件。
func openKey(path string) (*os.File, error) {
	named, err := os.Lstat(path)
	if err != nil || !named.Mode().IsRegular() || named.Mode().Perm() != 0o600 {
		return nil, errKeyFile
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errKeyFile
	}
	opened, err := f.Stat()
	// 检查之后被换掉或放宽权限，也不能用。
	if err != nil || !os.SameFile(named, opened) || opened.Mode().Perm() != 0o600 {
		_ = f.Close()
		return nil, errKeyFile
	}
	return f, nil
}

// parseKey 只认一段 PKCS#8 私钥，前后不能有别的内容。
func parseKey(raw []byte) (ed25519.PrivateKey, error) {
	block, rest := pem.Decode(raw)
	// 标准库会跳过开头的杂项，这里不允许。
	if !bytes.HasPrefix(raw, []byte("-----BEGIN ")) || block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errKeyContent
	}
	defer clear(block.Bytes)
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errKeyContent
	}
	// 安装程序只认 Ed25519，别的算法签了也没用。
	private, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errKeyContent
	}
	return private, nil
}
