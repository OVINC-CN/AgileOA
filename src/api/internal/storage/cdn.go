package storage

import (
	"context"
	"crypto/hmac"
	"crypto/md5" // #nosec G501 -- EdgeOne 鉴权方式 A 的协议规定使用 MD5。
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/OVINC-CN/AgileOA/src/api/internal/config"
	"github.com/OVINC-CN/AgileOA/src/api/internal/db"
)

const cdnSignatureCachePrefix = "storage:cdn:signature:"

// SignedCDNURL 为已获授权的私有对象生成短时链接，优先复用 Redis 中的签名。
func SignedCDNURL(ctx context.Context, object string) string {
	path := cdnObjectPath(object)
	return cdnURL(path, cachedCDNSignature(ctx, path))
}

// SignedCDNURLs 按对象键返回已获授权对象的短时链接，批量读取并填充签名缓存。
func SignedCDNURLs(ctx context.Context, objects map[string]struct{}) map[string]string {
	type target struct{ object, path string }
	targets := make([]target, 0, len(objects))
	for object := range objects {
		if object != "" {
			targets = append(targets, target{object: object, path: cdnObjectPath(object)})
		}
	}
	urls := make(map[string]string, len(targets))
	if len(targets) == 0 {
		return urls
	}

	// 整批共用缓存超时，读取失败时直接签发。
	var keys []string
	var cached []any
	var writes redis.Pipeliner
	if client := db.RDB(); client != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, config.Config.Redis.ReadTimeout)
		defer cancel()
		keys = make([]string, len(targets))
		for index, item := range targets {
			keys[index] = cdnSignatureCacheKey(item.path)
		}
		if values, err := client.MGet(ctx, keys...).Result(); err == nil {
			cached = values
			writes = client.Pipeline()
		}
	}

	// 命中保留剩余有效期，未命中的本地签名可直接用于响应。
	for index, item := range targets {
		var signature string
		if cached != nil {
			signature, _ = cached[index].(string)
		}
		if signature == "" {
			signature = newCDNSignature(item.path)
			if writes != nil {
				writes.SetNX(ctx, keys[index], signature, config.Config.CDN.SigningCacheTTL)
			}
		}
		urls[item.object] = cdnURL(item.path, signature)
	}
	if writes != nil && writes.Len() > 0 {
		_, _ = writes.Exec(ctx)
	}
	return urls
}

func cdnObjectPath(object string) string {
	// 对原始文件名进行路径编码，签名覆盖实际发送的转义路径，避免中文和特殊字符改变请求目标。
	rawPath := config.Config.CDN.PathPrefix + "/" + object
	return (&url.URL{Path: rawPath}).EscapedPath()
}

func cdnURL(path, signature string) string {
	cfg := config.Config.CDN
	return cfg.Domain + path + "?" + url.Values{cfg.Parameter: {signature}}.Encode()
}

func cachedCDNSignature(ctx context.Context, path string) string {
	client := db.RDB()
	if client == nil {
		return newCDNSignature(path)
	}

	// 复用 Redis 读取超时限制整个缓存操作，缓存不可用时继续签发。
	ctx, cancel := context.WithTimeout(ctx, config.Config.Redis.ReadTimeout)
	defer cancel()
	key := cdnSignatureCacheKey(path)
	cached, err := client.Get(ctx, key).Result()
	if err == nil && cached != "" {
		return cached
	}
	signature := newCDNSignature(path)
	if !errors.Is(err, redis.Nil) {
		return signature
	}

	// 并发未命中时只保留第一份签名及其过期时间，其他请求优先复用已写入的签名。
	ttl := config.Config.CDN.SigningCacheTTL
	written, err := client.SetNX(ctx, key, signature, ttl).Result()
	if err != nil || written {
		return signature
	}
	if cached, err := client.Get(ctx, key).Result(); err == nil && cached != "" {
		return cached
	}
	return signature
}

func cdnSignatureCacheKey(path string) string {
	cfg := config.Config.CDN
	// 使用密钥派生缓存键，切换 CDN 配置时避开旧缓存，键中不保存原始密钥或文件路径。
	scope := strings.Join(
		[]string{cfg.Domain, path, cfg.Parameter, cfg.SigningCacheTTL.String()},
		"\x00",
	)
	hash := hmac.New(sha256.New, []byte(cfg.SigningKey))
	_, _ = hash.Write([]byte(scope))
	return cdnSignatureCachePrefix + hex.EncodeToString(hash.Sum(nil))
}

func newCDNSignature(path string) string {
	// timestamp 是签发时间，边缘规则以签发时间加有效时长判断过期。
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	// 方式 A 用连字符分隔字段，随机值使用无连字符的十六进制字符串。
	var random [24]byte
	_, _ = rand.Read(random[:])
	nonce := hex.EncodeToString(random[:])
	input := fmt.Sprintf("%s-%s-%s-0-%s", path, stamp, nonce, config.Config.CDN.SigningKey)
	hash := md5.Sum([]byte(input)) // #nosec G401 -- 必须遵守 EdgeOne 方式 A 的签名协议。
	return stamp + "-" + nonce + "-0-" + hex.EncodeToString(hash[:])
}
