package data

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// WechatSession 微信 code2Session 响应
type WechatSession struct {
	OpenID     string `json:"openid"`
	SessionKey string `json:"session_key"`
	UnionID    string `json:"unionid"`
	ErrCode    int    `json:"errcode"`
	ErrMsg     string `json:"errmsg"`
}

// WechatPhoneData 解密后的手机号数据
type WechatPhoneData struct {
	PhoneNumber     string `json:"phoneNumber"`
	PurePhoneNumber string `json:"purePhoneNumber"`
	CountryCode     string `json:"countryCode"`
}

// WechatMiniClient 微信小程序 API HTTP 客户端
type WechatMiniClient struct {
	appID      string
	appSecret  string
	httpClient *http.Client
}

// AppID 返回配置的微信小程序 AppID
func (c *WechatMiniClient) AppID() string {
	return c.appID
}

// NewWechatMiniClient 创建微信小程序客户端
func NewWechatMiniClient(cfg *WechatMiniConfig) *WechatMiniClient {
	return &WechatMiniClient{
		appID:     cfg.AppID,
		appSecret: cfg.AppSecret,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// Code2Session 用登录 code 换取 openid 和 session_key
func (c *WechatMiniClient) Code2Session(code string) (*WechatSession, error) {
	// 占位凭据直接拦下：否则微信只回「40013 invalid appid」，排查时完全指不到
	// 「wechat.yaml 没被加载」这个真实根因
	if c.appID == "" || c.appID == PlaceholderWechatAppID {
		return nil, fmt.Errorf("微信小程序凭据未配置(appid=%q)，请检查启动参数 -c 指向的配置目录下的 wechat.yaml", c.appID)
	}
	url := fmt.Sprintf(
		"https://api.weixin.qq.com/sns/jscode2session?appid=%s&secret=%s&js_code=%s&grant_type=authorization_code",
		c.appID, c.appSecret, code,
	)

	resp, err := c.httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("code2Session request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("code2Session read body failed: %w", err)
	}

	var session WechatSession
	if err := json.Unmarshal(body, &session); err != nil {
		return nil, fmt.Errorf("code2Session parse failed: %w", err)
	}

	if session.ErrCode != 0 {
		return nil, fmt.Errorf("code2Session error: %d %s", session.ErrCode, session.ErrMsg)
	}

	return &session, nil
}

// GetPhoneNumberByCode 通过 getPhoneNumber 按钮返回的 phoneCode 获取手机号
func (c *WechatMiniClient) GetPhoneNumberByCode(phoneCode string) (string, error) {
	accessToken, err := c.GetAccessToken()
	if err != nil {
		return "", fmt.Errorf("get access_token failed: %w", err)
	}

	url := fmt.Sprintf("https://api.weixin.qq.com/wxa/business/getuserphonenumber?access_token=%s", accessToken)
	payload := map[string]interface{}{
		"code": phoneCode,
	}

	payloadBytes, _ := json.Marshal(payload)
	resp, err := c.httpClient.Post(url, "application/json", bytes.NewReader(payloadBytes))
	if err != nil {
		return "", fmt.Errorf("get phone number request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var result struct {
		ErrCode   int    `json:"errcode"`
		ErrMsg    string `json:"errmsg"`
		PhoneInfo struct {
			PhoneNumber     string `json:"phoneNumber"`
			PurePhoneNumber string `json:"purePhoneNumber"`
			CountryCode     string `json:"countryCode"`
		} `json:"phone_info"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("get phone number parse failed: %w", err)
	}

	if result.ErrCode != 0 {
		return "", fmt.Errorf("get phone number error: %d %s", result.ErrCode, result.ErrMsg)
	}

	return result.PhoneInfo.PurePhoneNumber, nil
}

// DecryptPhoneNumber AES-128-CBC 解密加密的手机号数据（旧版方式）
func (c *WechatMiniClient) DecryptPhoneNumber(sessionKey, encryptedData, iv string) (*WechatPhoneData, error) {
	aesKey, err := base64.StdEncoding.DecodeString(sessionKey)
	if err != nil {
		return nil, fmt.Errorf("decode session_key failed: %w", err)
	}

	ivBytes, err := base64.StdEncoding.DecodeString(iv)
	if err != nil {
		return nil, fmt.Errorf("decode iv failed: %w", err)
	}

	encryptedBytes, err := base64.StdEncoding.DecodeString(encryptedData)
	if err != nil {
		return nil, fmt.Errorf("decode encrypted_data failed: %w", err)
	}

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher failed: %w", err)
	}

	blockMode := cipher.NewCBCDecrypter(block, ivBytes)
	decrypted := make([]byte, len(encryptedBytes))
	blockMode.CryptBlocks(decrypted, encryptedBytes)

	// Remove PKCS#7 padding
	padding := int(decrypted[len(decrypted)-1])
	decrypted = decrypted[:len(decrypted)-padding]

	var phoneData WechatPhoneData
	if err := json.Unmarshal(decrypted, &phoneData); err != nil {
		return nil, fmt.Errorf("parse phone data failed: %w", err)
	}

	return &phoneData, nil
}

// GetAccessToken 获取微信服务端 access_token
func (c *WechatMiniClient) GetAccessToken() (string, error) {
	url := fmt.Sprintf(
		"https://api.weixin.qq.com/cgi-bin/token?grant_type=client_credential&appid=%s&secret=%s",
		c.appID, c.appSecret,
	)

	resp, err := c.httpClient.Get(url)
	if err != nil {
		return "", fmt.Errorf("get access_token request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("get access_token read body failed: %w", err)
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", fmt.Errorf("get access_token parse failed: %w", err)
	}

	if tokenResp.ErrCode != 0 {
		return "", fmt.Errorf("get access_token error: %d %s", tokenResp.ErrCode, tokenResp.ErrMsg)
	}

	return tokenResp.AccessToken, nil
}

// GenerateScheme 生成 URL Scheme，用于从 H5 或外部打开小程序
func (c *WechatMiniClient) GenerateScheme(path string) (string, error) {
	accessToken, err := c.GetAccessToken()
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf("https://api.weixin.qq.com/wxa/generatescheme?access_token=%s", accessToken)
	payload := map[string]interface{}{
		"jump_wxa": map[string]interface{}{
			"path":  path,
			"query": "",
		},
		"is_expire":   true,
		"expire_time": time.Now().Add(30 * 24 * time.Hour).Unix(),
	}

	payloadBytes, _ := json.Marshal(payload)
	resp, err := c.httpClient.Post(url, "application/json", bytes.NewReader(payloadBytes))
	if err != nil {
		return "", fmt.Errorf("generate scheme request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var result struct {
		Openlink string `json:"openlink"`
		ErrCode  int    `json:"errcode"`
		ErrMsg   string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("generate scheme parse failed: %w", err)
	}

	if result.ErrCode != 0 {
		return "", fmt.Errorf("generate scheme error: %d %s", result.ErrCode, result.ErrMsg)
	}

	return result.Openlink, nil
}
