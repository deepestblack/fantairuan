package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	guaziBaseURL       = "https://api.xqe4cxu.com"
	guaziSearchPath    = "/App/Index/findMoreVod"
	guaziAESKey        = "aaaabbbbccccdddd"
	guaziAESIV         = "1111222233334444"
	guaziSignatureSalt = "&ffddffujhjhgvdvdvdz4Y!s!2br"
	guaziUserAgent     = "Phenomara/1 CFNetwork/3896.200.61 Darwin/27.2.0"
	guaziPlayUserAgent = "AppleCoreMedia/1.0.0.24A5390f (iPhone; U; CPU OS 27_0 like Mac OS X; zh_cn)"
	guaziPageSize      = 30
)

var (
	guaziHosts         = []string{"https://api.xqe4cxu.com", "https://api.syq8gvw.com", "https://api.zjypp7x.com"}
	guaziPublicKeyDER  = "MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQCWJafJAdhTPWMrNpbmlk672o06smRwxe1LoHjy2XbLRaKIXfQJWgJTBhLH4qUIPMmpnIKQYqjMLTrJhwG5Bwsd3/15YHdL7eWad7lpomF5doOQmmexK2+gSBHmCOhXeumhrOD63vx8ERepxR6UCxTi5b5fZmqMdbLk45IW39mn6wIDAQAB"
	guaziPrivateKeyDER = "MIICdwIBADANBgkqhkiG9w0BAQEFAASCAmEwggJdAgEAAoGBAIz6Il0J5gXJ0bcOIUbQCOvohLQ0Q1bUFvYxLCtR28uIjudccb7Nlm7Kp7BVQ9Q9BF0S+FIwLJMqONf1BqNEnVS/7FWew6bERBAiEAhRrV2xew3fScsYD5W40cXsnVIT5WH/jp25H/RD4ir7d6xJiVvf8903jCArlpv6Mp5HQkDbAgMBAAECgYBuy38KQ+dFkVGCXlaEwqbgUMNKpPBvYwwQvKCMAy+MjGxTJHI4lHav6BFWIgzG1pWBWJFUdovxtPMrtmRbGGfUsQztGlYHXOMoW9fET53PE+thj9DDt2hvMAAzJCFnb7s9M7+mVRg7E2Bk9TOy9ygjjgzcdHLXIXEZsX3P0uIwMQJBANOzl5cmeMQ3UmapsGi0XDQggjT+x7+vSgO/gC8l1vGXri3rh1kja1LcE7s0vc4A7N/5YvXg9/a4AMUNnP2TMc8CQQCqeftMGVldzovvROcJqCAwA30L7Yi6KTZDZ1499MEj0jImILniTgbrqJP6RDkXpPgwZZ/qNvvFS5ROToAdyT81AkEAuT7mgCHu/Su3lBQaRJTGNerYZQ0otufo6TyyKw9+dWsXxCDcD7j5mcjwDxlImTGgFSDBYoxYDnDWY5fU7uLVawJAdXSqAdqNSiafH3HXxT2DP9GHfIpiY/E1I+e6dPGHiQiv6LkvmY6tEf0KR6pts67EGYRLU/IiMeNLAVDw0JTx6QJBALBvg+KtRtyp4duM3Q2/q+bmmqyAnb0aED2qLLaX7VZvrftJN70vaYS3siZR30UbLuTc2eyfl6i7+3ZJXc6QZpQ="
	guaziLoginPaths    = []string{"/App/User/login", "/App/Authentication/Device/signIn", "/App/Authentication/Device/signUp"}
	guaziResolutions   = []string{"1080", "720", "480"}
	guaziCatalogSub    = map[string]string{"1": "5", "2": "12", "3": "22", "4": "30"}
)

type guaziState struct {
	mu        sync.Mutex
	deviceID  string
	token     string
	tokenID   string
	hostIndex int
}

func (p *vodPlugin) guaziCache() *guaziState {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.guazi == nil {
		p.guazi = &guaziState{}
	}
	return p.guazi
}

func guaziUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		now := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(now >> (8 * (i % 8)))
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func guaziPKCS7Pad(data []byte) []byte {
	padding := aes.BlockSize - len(data)%aes.BlockSize
	result := make([]byte, len(data)+padding)
	copy(result, data)
	for i := len(data); i < len(result); i++ {
		result[i] = byte(padding)
	}
	return result
}

func guaziPKCS7Unpad(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("invalid padded length")
	}
	padding := int(data[len(data)-1])
	if padding < 1 || padding > aes.BlockSize || padding > len(data) {
		return nil, errors.New("invalid padding")
	}
	for _, value := range data[len(data)-padding:] {
		if int(value) != padding {
			return nil, errors.New("invalid padding")
		}
	}
	return data[:len(data)-padding], nil
}

func guaziAESEncryptWith(plain []byte, key, iv string) ([]byte, error) {
	if len(key) != aes.BlockSize || len(iv) != aes.BlockSize {
		return nil, errors.New("aes key and iv must be 16 bytes")
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, err
	}
	padded := guaziPKCS7Pad(plain)
	result := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(result, padded)
	return result, nil
}

func guaziAESDecryptWith(ciphertext []byte, key, iv string) ([]byte, error) {
	if len(key) != aes.BlockSize || len(iv) != aes.BlockSize {
		return nil, errors.New("aes key and iv must be 16 bytes")
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext length")
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, []byte(iv)).CryptBlocks(plain, ciphertext)
	return guaziPKCS7Unpad(plain)
}

func guaziAESEncrypt(plain []byte) (string, error) {
	encrypted, err := guaziAESEncryptWith(plain, guaziAESKey, guaziAESIV)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(encrypted), nil
}

func guaziRSAPublicKey() (*rsa.PublicKey, error) {
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(guaziPublicKeyDER))
	if err != nil {
		return nil, err
	}
	if parsed, err := x509.ParsePKIXPublicKey(der); err == nil {
		if key, ok := parsed.(*rsa.PublicKey); ok {
			return key, nil
		}
	}
	return x509.ParsePKCS1PublicKey(der)
}

func guaziRSAPrivateKey() (*rsa.PrivateKey, error) {
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(guaziPrivateKeyDER))
	if err != nil {
		return nil, err
	}
	if parsed, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if key, ok := parsed.(*rsa.PrivateKey); ok {
			return key, nil
		}
	}
	return x509.ParsePKCS1PrivateKey(der)
}

func guaziRSAEncrypt(key *rsa.PublicKey, plain []byte) (string, error) {
	encrypted, err := rsa.EncryptPKCS1v15(rand.Reader, key, plain)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

func guaziRSADecrypt(key *rsa.PrivateKey, ciphertext []byte) ([]byte, error) {
	return rsa.DecryptPKCS1v15(rand.Reader, key, ciphertext)
}

func guaziSignature(tokenID, token, requestKey, keys string, timestamp int64) string {
	raw := fmt.Sprintf(
		"token_id=%s,token=%s,phone_type=2,request_key=%s,app_id=1,time=%d,keys=%s*%s",
		tokenID, token, requestKey, timestamp, keys, guaziSignatureSalt,
	)
	digest := md5.Sum([]byte(raw))
	return strings.ToUpper(hex.EncodeToString(digest[:]))
}

func guaziDecodeMap(body []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(trimJSONPrefix(body)))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if value == nil {
		return nil, errors.New("empty object")
	}
	return value, nil
}

func guaziText(value any) string {
	switch current := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(current)
	case json.Number:
		return current.String()
	case float64:
		return strconv.FormatFloat(current, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(current), 'f', -1, 32)
	case int:
		return strconv.Itoa(current)
	case int64:
		return strconv.FormatInt(current, 10)
	case int32:
		return strconv.FormatInt(int64(current), 10)
	case bool:
		if current {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func guaziField(object map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := guaziText(object[key]); value != "" {
			return value
		}
	}
	return ""
}

func guaziDecodeResponse(body []byte) (map[string]any, error) {
	outer, err := guaziDecodeMap(body)
	if err != nil {
		return nil, business("PARSE_ERROR", "瓜子响应无法解析", false, err)
	}
	code := int64(200)
	if rawCode, ok := outer["code"]; ok && rawCode != nil {
		if parsed, ok := numberFromAny(rawCode); ok {
			code = parsed
		} else if text := guaziText(rawCode); text != "" {
			if value, err := strconv.ParseInt(text, 10, 64); err == nil {
				code = value
			}
		}
	}
	if code != 200 {
		return nil, business("PROVIDER_UNAVAILABLE", fmt.Sprintf("瓜子接口 %d %s", code, guaziField(outer, "msg", "message")), false, nil)
	}
	data, ok := outer["data"].(map[string]any)
	if !ok || data == nil {
		return nil, business("PARSE_ERROR", "瓜子响应无 data", false, nil)
	}
	responseKey := guaziField(data, "response_key")
	keys := guaziField(data, "keys")
	if responseKey == "" || keys == "" {
		return data, nil
	}
	keyCipher, err := base64.StdEncoding.DecodeString(keys)
	if err != nil {
		return nil, business("PARSE_ERROR", "瓜子响应密钥无法解析", false, err)
	}
	privateKey, err := guaziRSAPrivateKey()
	if err != nil {
		return nil, business("INTERNAL_ERROR", "瓜子响应私钥无效", false, err)
	}
	keyPlain, err := guaziRSADecrypt(privateKey, keyCipher)
	if err != nil {
		return nil, business("PARSE_ERROR", "瓜子响应密钥解密失败", false, err)
	}
	var payloadKey struct {
		Key string `json:"key"`
		IV  string `json:"iv"`
	}
	if err := json.Unmarshal(keyPlain, &payloadKey); err != nil {
		return nil, business("PARSE_ERROR", "瓜子响应密钥格式无效", false, err)
	}
	bodyCipher, err := hex.DecodeString(responseKey)
	if err != nil {
		bodyCipher, err = base64.StdEncoding.DecodeString(responseKey)
	}
	if err != nil {
		return nil, business("PARSE_ERROR", "瓜子响应密文无法解析", false, err)
	}
	plain, err := guaziAESDecryptWith(bodyCipher, payloadKey.Key, payloadKey.IV)
	if err != nil {
		return nil, business("PARSE_ERROR", "瓜子响应解密失败", false, err)
	}
	decoded, err := guaziDecodeMap(plain)
	if err != nil {
		return nil, business("PARSE_ERROR", "瓜子响应内容无法解析", false, err)
	}
	return decoded, nil
}

func guaziHeaders(state sourceState, deviceID string) map[string]string {
	return map[string]string{
		"Content-Type":    "application/json",
		"Accept":          "application/json, text/plain, */*",
		"Version":         "2026033001",
		"api-ver":         "3.0.6.3",
		"packagename":     "com.jfm202203",
		"code":            "GZ0520",
		"ver":             "3.0.6.3",
		"deviceid":        deviceID,
		"ip":              "",
		"lang":            "zh_cn",
		"User-Agent":      firstNonEmpty(state.userAgent, guaziUserAgent),
		"parent-code":     "",
		"Accept-Encoding": "identity",
	}
}

func (p *vodPlugin) guaziSignedPost(
	ctx context.Context,
	state sourceState,
	host, path string,
	inner map[string]any,
	token, tokenID, deviceID string,
) (map[string]any, error) {
	innerBody, err := json.Marshal(inner)
	if err != nil {
		return nil, business("INTERNAL_ERROR", "瓜子请求编码失败", false, err)
	}
	requestKey, err := guaziAESEncrypt(innerBody)
	if err != nil {
		return nil, business("INTERNAL_ERROR", "瓜子请求加密失败", false, err)
	}
	publicKey, err := guaziRSAPublicKey()
	if err != nil {
		return nil, business("INTERNAL_ERROR", "瓜子公钥无效", false, err)
	}
	keyPayload, err := json.Marshal(map[string]string{"key": guaziAESKey, "iv": guaziAESIV})
	if err != nil {
		return nil, business("INTERNAL_ERROR", "瓜子密钥编码失败", false, err)
	}
	keys, err := guaziRSAEncrypt(publicKey, keyPayload)
	if err != nil {
		return nil, business("INTERNAL_ERROR", "瓜子密钥加密失败", false, err)
	}
	timestamp := time.Now().Unix()
	body, err := json.Marshal(map[string]any{
		"token":       token,
		"token_id":    tokenID,
		"time":        timestamp,
		"app_id":      "1",
		"phone_type":  "2",
		"keys":        keys,
		"request_key": requestKey,
		"signature":   guaziSignature(tokenID, token, requestKey, keys, timestamp),
		"ad_version":  1,
	})
	if err != nil {
		return nil, business("INTERNAL_ERROR", "瓜子请求编码失败", false, err)
	}
	target := strings.TrimRight(host, "/") + path
	response, err := rawHTTPRequest(ctx, "POST", target, guaziHeaders(state, deviceID), body, state.timeoutMs)
	if err != nil {
		return nil, err
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, upstreamStatusError(response.Status, response.Headers)
	}
	return guaziDecodeResponse(response.Body)
}

func guaziRetryable(err error) bool {
	var businessErr *spider.BusinessError
	if errors.As(err, &businessErr) {
		return businessErr.Retryable
	}
	return false
}

func (p *vodPlugin) guaziEnsureToken(ctx context.Context, state sourceState, definition sourceDefinition) (string, string, error) {
	cache := p.guaziCache()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.token != "" {
		return cache.token, cache.tokenID, nil
	}
	if len(guaziHosts) == 0 {
		return "", "", business("PROVIDER_UNAVAILABLE", "瓜子无可用域名", false, nil)
	}
	if cache.deviceID == "" {
		cache.deviceID = guaziUUIDv4()
	}
	var lastErr error
	for hostAttempt := 0; hostAttempt < len(guaziHosts); hostAttempt++ {
		host := guaziHosts[cache.hostIndex%len(guaziHosts)]
		hostFailed := false
		for _, path := range guaziLoginPaths {
			data, err := p.guaziSignedPost(ctx, state, host, path, map[string]any{
				"new_key": cache.deviceID,
				"old_key": cache.deviceID,
			}, "", "", cache.deviceID)
			if err != nil {
				lastErr = err
				if guaziRetryable(err) {
					hostFailed = true
					break
				}
				continue
			}
			token := guaziField(data, "token")
			if token == "" {
				lastErr = business("AUTHENTICATION_REQUIRED", "瓜子登录未返回 token", false, nil)
				continue
			}
			cache.token = token
			cache.tokenID = guaziField(data, "token_id", "app_user_id")
			return cache.token, cache.tokenID, nil
		}
		if !hostFailed {
			break
		}
		cache.hostIndex = (cache.hostIndex + 1) % len(guaziHosts)
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		lastErr = business("AUTHENTICATION_REQUIRED", "瓜子登录失败", false, nil)
	}
	return "", "", lastErr
}

func (p *vodPlugin) guaziRequest(
	ctx context.Context,
	state sourceState,
	definition sourceDefinition,
	path string,
	build func(token, tokenID string) map[string]any,
) (map[string]any, error) {
	if len(guaziHosts) == 0 {
		return nil, business("PROVIDER_UNAVAILABLE", "瓜子无可用域名", false, nil)
	}
	cache := p.guaziCache()
	var lastErr error
	for attempt := 0; attempt <= len(guaziHosts); attempt++ {
		token, tokenID, err := p.guaziEnsureToken(ctx, state, definition)
		if err != nil {
			return nil, err
		}
		cache.mu.Lock()
		host := guaziHosts[cache.hostIndex%len(guaziHosts)]
		deviceID := cache.deviceID
		cache.mu.Unlock()
		data, err := p.guaziSignedPost(ctx, state, host, path, build(token, tokenID), token, tokenID, deviceID)
		if err == nil {
			return data, nil
		}
		lastErr = err
		if !guaziRetryable(err) || ctx.Err() != nil {
			return nil, err
		}
		cache.mu.Lock()
		cache.hostIndex = (cache.hostIndex + 1) % len(guaziHosts)
		cache.token = ""
		cache.tokenID = ""
		cache.mu.Unlock()
	}
	if lastErr == nil {
		lastErr = business("PROVIDER_UNAVAILABLE", "瓜子请求失败", true, nil)
	}
	return nil, lastErr
}

func guaziKind(object map[string]any) spider.MediaKind {
	switch guaziField(object, "t_id", "type_id") {
	case "1":
		return spider.MediaKindMovie
	case "2":
		return spider.MediaKindSeries
	case "3":
		return spider.MediaKindVariety
	case "4":
		return spider.MediaKindAnime
	default:
		return spider.MediaKindOther
	}
}

func guaziMediaItem(definition sourceDefinition, object map[string]any) (spider.MediaItem, bool) {
	if guaziField(object, "pay_has_paid_episode") == "1" {
		return spider.MediaItem{}, false
	}
	id := guaziField(object, "vod_id", "id")
	title := cleanText(guaziField(object, "vod_name", "c_name", "cf_name", "title"))
	if id == "" || title == "" {
		return spider.MediaItem{}, false
	}
	cover := coverURL(absoluteURL(definition.BaseURL, guaziField(object, "vod_pic", "c_pic", "pic")))
	remarks := cleanText(firstNonEmpty(
		guaziField(object, "new_continue"),
		guaziField(object, "vod_remarks", "vod_title", "vod_scroe", "vod_douban_score"),
	))
	item := spider.MediaItem{
		ExternalID: truncate(definition.ID+":"+id, 256),
		Title:      truncate(title, 512),
		Subtitle:   truncate(remarks, 256),
		Kind:       guaziKind(object),
		CoverURL:   cover,
	}
	if year, err := strconv.Atoi(guaziField(object, "vod_year", "year")); err == nil && year >= 1900 && year <= 2100 {
		item.Year = &year
	}
	return item, true
}

func guaziMediaItems(definition sourceDefinition, raw any) []spider.MediaItem {
	list, ok := raw.([]any)
	if !ok {
		return []spider.MediaItem{}
	}
	items := make([]spider.MediaItem, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, entry := range list {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		item, ok := guaziMediaItem(definition, object)
		if !ok || seen[item.ExternalID] {
			continue
		}
		seen[item.ExternalID] = true
		items = append(items, item)
	}
	return items
}

func (p *vodPlugin) guaziHome(ctx context.Context, state sourceState, definition sourceDefinition) (spider.HomeResult, error) {
	data, err := p.guaziRequest(ctx, state, definition, "/App/IndexList/index", func(string, string) map[string]any {
		return map[string]any{"pid": "1"}
	})
	if err != nil {
		return spider.HomeResult{}, err
	}
	groups, _ := data["list"].([]any)
	sections := make([]spider.HomeSection, 0, len(groups))
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			continue
		}
		items := guaziMediaItems(definition, group["list"])
		if len(items) == 0 {
			continue
		}
		name := cleanText(guaziField(group, "type", "name", "title"))
		if name == "" {
			name = "首页推荐"
		}
		sections = append(sections, spider.NewMediaSection(
			fmt.Sprintf("%s-home-%d", definition.ID, len(sections)),
			definition.Name+" · "+name,
			spider.HomeSectionTypeMediaList,
			items,
		))
	}
	return spider.HomeResult{Sections: sections}, nil
}

func (p *vodPlugin) guaziCatalog(ctx context.Context, state sourceState, definition sourceDefinition, categoryID string, page int) (spider.PageResult[spider.MediaItem], error) {
	sub, ok := guaziCatalogSub[categoryID]
	if !ok {
		return spider.PageResult[spider.MediaItem]{}, business("INVALID_ARGUMENT", "category does not exist", false, nil)
	}
	if page < 1 {
		page = 1
	}
	data, err := p.guaziRequest(ctx, state, definition, "/App/IndexList/indexList", func(string, string) map[string]any {
		return map[string]any{
			"area":     "0",
			"sub":      sub,
			"year":     "0",
			"pageSize": strconv.Itoa(guaziPageSize),
			"sort":     "d_id",
			"page":     strconv.Itoa(page),
			"tid":      categoryID,
		}
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := guaziMediaItems(definition, data["list"])
	total := int64(-1)
	if parsed, ok := numberFromAny(data["total"]); ok && parsed >= 0 {
		total = parsed
	}
	hasMore := len(items) >= guaziPageSize
	if total >= 0 {
		hasMore = int64(page*guaziPageSize) < total && len(items) > 0
	}
	return finishPage(items, total, page, hasMore), nil
}

func (p *vodPlugin) guaziSearch(ctx context.Context, state sourceState, definition sourceDefinition, keyword string, page int) (spider.PageResult[spider.MediaItem], error) {
	if page < 1 {
		page = 1
	}
	data, err := p.guaziRequest(ctx, state, definition, guaziSearchPath, func(string, string) map[string]any {
		return map[string]any{
			"keywords":  keyword,
			"order_val": "1",
			"page":      strconv.Itoa(page),
			"pageSize":  strconv.Itoa(guaziPageSize),
		}
	})
	if err != nil {
		return spider.PageResult[spider.MediaItem]{}, err
	}
	items := guaziMediaItems(definition, data["list"])
	total := int64(-1)
	if parsed, ok := numberFromAny(data["total"]); ok && parsed >= 0 {
		total = parsed
	}
	hasMore := len(items) >= guaziPageSize
	if total >= 0 {
		hasMore = int64(page*guaziPageSize) < total && len(items) > 0
	}
	return finishPage(items, total, page, hasMore), nil
}

func guaziMediaID(definition sourceDefinition, externalID string) (string, error) {
	prefix := definition.ID + ":"
	if !strings.HasPrefix(externalID, prefix) {
		return "", business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	id := strings.TrimPrefix(externalID, prefix)
	if !digitsOnly(id) {
		return "", business("INVALID_ARGUMENT", "无效的资源标识", false, nil)
	}
	return id, nil
}

func guaziGroupID(definition sourceDefinition, mediaID string) string {
	return definition.ID + ":" + mediaID + ":play"
}

func guaziEpisodeResourceID(definition sourceDefinition, mediaID, vurlID, domainType, resolution string) string {
	return fmt.Sprintf("%s:%s:%s:%s:%s", definition.ID, mediaID, vurlID, domainType, resolution)
}

func guaziEpisodes(definition sourceDefinition, mediaID string, data map[string]any) []spider.Episode {
	rawList, _ := data["list"].([]any)
	type guaziEpisodeEntry struct {
		sort    int
		order   int
		episode spider.Episode
	}
	entries := make([]guaziEpisodeEntry, 0, len(rawList))
	for rawIndex, rawItem := range rawList {
		item, ok := rawItem.(map[string]any)
		if !ok || !guaziPlayableValue(item["pay_playable"]) {
			continue
		}
		play, _ := item["play"].(map[string]any)
		if len(play) == 0 {
			continue
		}
		var selectedParam, selectedResolution string
		for _, resolution := range guaziResolutions {
			node, ok := play[resolution].(map[string]any)
			if !ok || guaziField(node, "show_type") == "2" {
				continue
			}
			param := guaziField(node, "param")
			if param == "" {
				continue
			}
			selectedParam = param
			selectedResolution = resolution
			break
		}
		if selectedParam == "" {
			continue
		}
		query, err := url.ParseQuery(strings.TrimPrefix(selectedParam, "?"))
		if err != nil {
			continue
		}
		vurlID := query.Get("vurl_id")
		domainType := query.Get("domain_type")
		resolution := firstNonEmpty(query.Get("resolution"), selectedResolution)
		if vurlID == "" || domainType == "" || resolution == "" {
			continue
		}
		vodID := firstNonEmpty(query.Get("vod_d_id"), query.Get("vod_id"), mediaID)
		resourceID := guaziEpisodeResourceID(definition, vodID, vurlID, domainType, resolution)
		title := cleanText(guaziField(item, "title", "name"))
		if title == "" {
			title = fmt.Sprintf("第%d集", rawIndex+1)
		}
		sortValue, _ := strconv.Atoi(guaziField(item, "sort"))
		entries = append(entries, guaziEpisodeEntry{
			sort:  sortValue,
			order: rawIndex,
			episode: spider.Episode{
				ExternalID: truncate(resourceID, 256),
				Name:       truncate(title, 512),
				Resource: spider.ResourceRef{
					ID:         truncate("guazi-"+vurlID+"-"+resolution, 256),
					Kind:       "spider_play_id",
					ExternalID: truncate(resourceID, 256),
				},
			},
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].sort != entries[j].sort {
			return entries[i].sort < entries[j].sort
		}
		return entries[i].order < entries[j].order
	})
	episodes := make([]spider.Episode, 0, len(entries))
	for index, entry := range entries {
		episode := entry.episode
		episode.Index = index + 1
		episodes = append(episodes, episode)
	}
	return episodes
}

func guaziPlayableValue(raw any) bool {
	value := strings.ToLower(strings.TrimSpace(guaziText(raw)))
	return value != "0" && value != "false"
}

func (p *vodPlugin) guaziEpisodes(ctx context.Context, state sourceState, definition sourceDefinition, mediaID string) ([]spider.Episode, error) {
	data, err := p.guaziRequest(ctx, state, definition, "/App/Resource/Vurl/show", func(string, string) map[string]any {
		return map[string]any{
			"vurl_cloud_id": "2",
			"vod_d_id":      mediaID,
		}
	})
	if err != nil {
		return nil, err
	}
	return guaziEpisodes(definition, mediaID, data), nil
}

func (p *vodPlugin) guaziDetail(ctx context.Context, state sourceState, definition sourceDefinition, externalID string) (spider.MediaDetail, error) {
	mediaID, err := guaziMediaID(definition, externalID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	data, err := p.guaziRequest(ctx, state, definition, "/App/IndexPlay/playInfo", func(token, tokenID string) map[string]any {
		return map[string]any{
			"token_id":    "",
			"vod_id":      mediaID,
			"mobile_time": strconv.FormatInt(time.Now().Unix(), 10),
			"token":       token,
		}
	})
	if err != nil {
		return spider.MediaDetail{}, err
	}
	info, ok := data["vodInfo"].(map[string]any)
	if !ok || len(info) == 0 {
		return spider.MediaDetail{}, business("PARSE_ERROR", "瓜子详情数据无法解析", false, nil)
	}
	item, ok := guaziMediaItem(definition, info)
	if !ok {
		return spider.MediaDetail{}, business("NOT_FOUND", "上游没有该媒体", false, nil)
	}
	item.ExternalID = truncate(definition.ID+":"+mediaID, 256)
	item.Kind = guaziKind(info)
	area := cleanText(guaziField(info, "vod_area"))
	if area != "" {
		item.Area = []string{truncate(area, 64)}
	}
	description := cleanText(guaziField(info, "vod_use_content"))
	if description == "" {
		description = "内详"
	}
	episodes, err := p.guaziEpisodes(ctx, state, definition, mediaID)
	if err != nil {
		return spider.MediaDetail{}, err
	}
	groups := []spider.EpisodeGroup{}
	if len(episodes) > 0 {
		groups = append(groups, spider.EpisodeGroup{
			ExternalID: truncate(guaziGroupID(definition, mediaID), 256),
			Name:       "专线播放",
			Episodes:   episodes,
		})
	}
	return spider.MediaDetail{
		Media:         item,
		Description:   truncate(description, 16384),
		Credits:       jpysCredits(guaziField(info, "vod_director"), guaziField(info, "vod_actor")),
		Genres:        item.Genres,
		EpisodeGroups: groups,
	}, nil
}

func (p *vodPlugin) guaziPlaySources(ctx context.Context, state sourceState, definition sourceDefinition, mediaExternalID, groupExternalID string) (spider.EpisodeGroup, error) {
	mediaID, err := guaziMediaID(definition, mediaExternalID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	episodes, err := p.guaziEpisodes(ctx, state, definition, mediaID)
	if err != nil {
		return spider.EpisodeGroup{}, err
	}
	if len(episodes) == 0 {
		return spider.EpisodeGroup{}, business("FILE_NOT_PLAYABLE", "该媒体没有可播放的剧集", false, nil)
	}
	group := spider.EpisodeGroup{
		ExternalID: truncate(guaziGroupID(definition, mediaID), 256),
		Name:       "专线播放",
		Episodes:   episodes,
	}
	if groupExternalID != "" && groupExternalID != group.ExternalID {
		return spider.EpisodeGroup{}, business("NOT_FOUND", "线路不存在", false, nil)
	}
	return group, nil
}

func guaziURLFromData(data map[string]any) string {
	if value := guaziField(data, "url"); value != "" {
		return value
	}
	if nested, ok := data["data"].(map[string]any); ok {
		return guaziField(nested, "url")
	}
	return ""
}

func (p *vodPlugin) guaziResolve(ctx context.Context, state sourceState, definition sourceDefinition, ref spider.ResourceRef) (spider.ResolveResult, error) {
	if ref.Kind != "spider_play_id" {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "不支持的资源类型", false, nil)
	}
	rawID := firstNonEmpty(ref.ExternalID, ref.ID)
	prefix := definition.ID + ":"
	if !strings.HasPrefix(rawID, prefix) {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "资源不属于当前源", false, nil)
	}
	parts := strings.Split(strings.TrimPrefix(rawID, prefix), ":")
	if len(parts) != 4 {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	mediaID, vurlID, domainType, resolution := parts[0], parts[1], parts[2], parts[3]
	if !digitsOnly(mediaID) || !digitsOnly(vurlID) || !digitsOnly(domainType) || !digitsOnly(resolution) {
		return spider.ResolveResult{}, business("INVALID_ARGUMENT", "无效的播放资源标识", false, nil)
	}
	data, err := p.guaziRequest(ctx, state, definition, "/App/Resource/VurlDetail/showOne", func(string, string) map[string]any {
		return map[string]any{
			"domain_type": domainType,
			"vod_id":      mediaID,
			"type":        "play",
			"resolution":  resolution,
			"vurl_id":     vurlID,
		}
	})
	if err != nil {
		return spider.ResolveResult{}, err
	}
	streamURL := strings.TrimSpace(guaziURLFromData(data))
	if streamURL == "" {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "该剧集没有可播放的视频直链", false, nil)
	}
	protocolName, container, mimeType, ok := directMediaType(streamURL)
	if !ok {
		return spider.ResolveResult{}, business("FILE_NOT_PLAYABLE", "不支持的视频格式", false, nil)
	}
	return spider.NewCandidatesResult([]spider.VODMediaCandidate{{
		ID:        truncate(firstNonEmpty(ref.ID, "guazi-candidate"), 256),
		Protocol:  protocolName,
		Delivery:  "direct",
		URL:       streamURL,
		Headers:   map[string]string{"User-Agent": guaziPlayUserAgent},
		MIMEType:  mimeType,
		Container: container,
	}}), nil
}
