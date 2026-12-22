// 选择只暂存固定组序的位图，引用按批次和完整选择计算。
package perstore

import (
	"bytes"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/roles"
)

// selectionRef 不接受调用方指定的文件名。
func selectionRef(scope string, bits []byte) string {
	return digest(bytes.Join([][]byte{[]byte(scope), bits}, []byte{0}))
}

// StoreSelection 同一完整选择重传时复用原件。
func StoreSelection(scope string, bits []byte) (string, error) {
	if !batchDigest.MatchString(scope) || len(bits) == 0 || len(bits) > 1250 {
		return "", roles.ErrInvalid
	}
	root, err := materialRoot()
	if err != nil {
		return "", err
	}
	defer cleanup.Finish(root.Close)
	ref := selectionRef(scope, bits)
	chunks := ImportChunks{Scope: "select-" + ref}
	return ref, chunks.put(root, 1, bits)
}

// LoadSelection 位图的摘要、组序、批次和登录主体必须一致。
func LoadSelection(scope, ref string) ([]byte, error) {
	if !batchDigest.MatchString(ref) {
		return nil, roles.ErrConflict
	}
	root, err := materialRoot()
	if err != nil {
		return nil, err
	}
	// 原文件不可被其他批次或其他人引用。
	defer cleanup.Finish(root.Close)
	chunks := ImportChunks{Scope: "select-" + ref}
	bits, err := readPart(root, chunks.key(1))
	if err != nil || len(bits) > 1250 || selectionRef(scope, bits) != ref {
		return nil, roles.ErrConflict
	}
	return bits, nil
}
