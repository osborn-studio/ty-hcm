// 配置人员通过平台原身份链核验；密码只从无回显的管道或私有文件读取。
package perconfig

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"

	platformcrypto "github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// ErrAuthentication 统一表示账号、口令、选账或身份无效，不回显原因。
var ErrAuthentication = errors.New("PER_CONFIG_AUTH_FAILED")

// loginCredentials 是一次命令的账号与目标账套，口令由独立输入提供。
type loginCredentials struct {
	Username string // 平台登录名
	BookID   int64  // 目标账套
	Password []byte // 仅本次登录使用，调用后清零
}

// login 使用一次性进程内传输密钥，平台仍验证原账号凭据与选账资格。
func login(ctx context.Context, db *ent.Client, cred loginCredentials) (identity.Actor, error) {
	if db == nil || cred.Username == "" || cred.BookID <= 0 || len(cred.Password) == 0 || len(cred.Password) > 72 {
		return identity.Actor{}, ErrAuthentication
	}
	key := rand.Text()[:16]
	manager := identity.New(db, key)
	manager.EnableBookSelection()
	encoded, err := platformcrypto.AesEncrypt(cred.Password, []byte(key), []byte(key))
	if err != nil {
		return identity.Actor{}, ErrAuthentication
	}
	defer clear(encoded)
	// 密文仅用于调用原平台协议，不输出令牌或口令。
	tokens, err := manager.Login(ctx, cred.Username, base64.StdEncoding.EncodeToString(encoded))
	if err != nil {
		return identity.Actor{}, ErrAuthentication
	}
	return selectActor(ctx, manager, tokens.Access, cred.BookID)
}

// selectActor 选定请求账套并解析当前会话身份。
func selectActor(ctx context.Context, manager *identity.Manager, token string, bookID int64) (identity.Actor, error) {
	tokens, err := manager.SelectBook(ctx, token, bookID)
	if err != nil {
		return identity.Actor{}, ErrAuthentication
	}
	actor, err := manager.Resolve(ctx, tokens.Access)
	if err != nil || actor.BookID != bookID || !actor.SelectionEnabled || actor.MembershipID == 0 {
		return identity.Actor{}, ErrAuthentication
	}
	return actor, nil
}

// stdinPassword 拒绝终端回显和空口令，只从管道或私有普通文件读取一次。
func stdinPassword() ([]byte, error) {
	input := os.Stdin
	info, err := input.Stat()
	if err != nil || !passwordInputAllowed(info) {
		return nil, ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(input, 75))
	if err != nil || len(raw) > 73 || !passwordInputUnchanged(input, info) {
		clear(raw)
		return nil, ErrInvalid
	}
	// 管道可附加一个换行，平台 BCrypt 最多接收 72 字节。
	raw = bytes.TrimSuffix(raw, []byte("\n"))
	raw = bytes.TrimSuffix(raw, []byte("\r"))
	if len(raw) == 0 || len(raw) > 72 {
		clear(raw)
		return nil, ErrInvalid
	}
	return raw, nil
}

// passwordInputAllowed 管道不落盘，普通文件必须由当前用户持有且仅本人有权访问。
func passwordInputAllowed(info os.FileInfo) bool {
	mode := info.Mode()
	if mode&os.ModeNamedPipe != 0 {
		return true
	}
	return mode.IsRegular() && mode.Perm()&0077 == 0 && mode.Perm()&0400 != 0 && passwordFileOwner(info)
}

// passwordInputUnchanged 重定向后只有已打开的描述符，读取结束再次核验同一文件的权限。
func passwordInputUnchanged(input *os.File, before os.FileInfo) bool {
	if !before.Mode().IsRegular() {
		return true
	}
	after, err := input.Stat()
	return err == nil && os.SameFile(before, after) && passwordInputAllowed(after)
}
