package storage

import (
	"context"
	"crypto/md5" // #nosec G501 -- 测试 EdgeOne 指定的 MD5 协议。
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/OVINC-CN/AgileOA/src/api/internal/config"
	"github.com/OVINC-CN/AgileOA/src/api/internal/db"
)

func TestSignedCDNURLUsesIssueTimeAndCustomParameter(t *testing.T) {
	if db.RDB() != nil {
		t.Skip("此用例验证未启用 Redis 时的按需签发")
	}
	original := config.Config.CDN
	t.Cleanup(func() { config.Config.CDN = original })
	config.Config.CDN.Domain = "https://cdn.example.com"
	config.Config.CDN.PathPrefix = "/files"
	config.Config.CDN.Parameter = "eo-sign"
	config.Config.CDN.SigningKey = "fictional-signing-key"
	const object = "workspaces/w7m2k9p4s6n8c3x5/projects/1/项目说明 #1?.pdf"
	before := time.Now().Unix()
	signedURL := SignedCDNURL(t.Context(), object)
	target, err := url.Parse(signedURL)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(target.Query().Get("eo-sign"), "-")
	if len(parts) != 4 || parts[2] != "0" {
		t.Fatal("签名格式或用户占位不符合方式 A")
	}
	issuedAt, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || issuedAt < before || issuedAt > time.Now().Unix() {
		t.Fatal("签名未使用签发时间")
	}
	expected := md5.Sum(
		[]byte(target.EscapedPath() + "-" + parts[0] + "-" + parts[1] + "-0-fictional-signing-key"),
	) // #nosec G401 -- EdgeOne 方式 A。
	if parts[3] != hex.EncodeToString(expected[:]) || target.Host != "cdn.example.com" ||
		target.Path != "/files/"+object {
		t.Fatal("路径前缀或 MD5 签名不正确")
	}
	anotherURL := SignedCDNURL(t.Context(), object)
	if anotherURL == signedURL {
		t.Fatal("按需签名复用了随机串")
	}
	config.Config.CDN.Parameter = "custom-auth"
	customURL := SignedCDNURL(t.Context(), object)
	custom, err := url.Parse(customURL)
	if err != nil || custom.Query().Get("custom-auth") == "" ||
		custom.Query().Get("eo-sign") != "" {
		t.Fatal("自定义签名参数未生效")
	}
}

func TestSignedCDNURLReusesRedisSignatureUntilExpiration(t *testing.T) {
	client := db.RDB()
	if client == nil {
		t.Skip("签名缓存测试需要配置独立测试 Redis")
	}
	original := config.Config.CDN
	t.Cleanup(func() { config.Config.CDN = original })
	config.Config.CDN.Domain = "https://cdn.example.com"
	config.Config.CDN.PathPrefix = "/files"
	config.Config.CDN.Parameter = "eo-sign"
	config.Config.CDN.SigningKey = rand.Text()
	const cacheTTL = 2 * time.Minute
	config.Config.CDN.SigningCacheTTL = cacheTTL
	const object = "workspaces/w7m2k9p4s6n8c3x5/projects/1/fixture.pdf"
	ctx := t.Context()
	key := cdnSignatureCacheKey("/files/" + object)
	defer func() { _ = client.Del(ctx, key).Err() }()

	first := SignedCDNURL(ctx, object)
	if ttl, err := client.PTTL(ctx, key).Result(); err != nil ||
		ttl <= time.Minute || ttl > cacheTTL {
		t.Fatal("签名未按配置写入带有效期的缓存")
	}

	// 缩短剩余时间以验证命中缓存不会重置有效期。
	if ok, err := client.Expire(ctx, key, time.Minute).Result(); err != nil || !ok {
		t.Fatal("无法设置缓存剩余时间")
	}
	if SignedCDNURL(ctx, object) != first {
		t.Fatal("缓存命中时没有复用签名")
	}
	if ttl, err := client.PTTL(ctx, key).Result(); err != nil || ttl <= 0 || ttl > time.Minute {
		t.Fatal("缓存命中后有效期发生变化")
	}
	if ok, err := client.Expire(ctx, key, 0).Result(); err != nil || !ok {
		t.Fatal("无法使签名缓存过期")
	}
	if SignedCDNURL(ctx, object) == first {
		t.Fatal("缓存过期后没有重新签发")
	}
}

func TestSignedCDNURLsWithoutRedis(t *testing.T) {
	if db.RDB() != nil {
		t.Skip("此用例验证未启用 Redis 时的按需签发")
	}
	setBatchCDNConfig(t)
	const object = "avatars/头像 #1?.png"
	urls := SignedCDNURLs(t.Context(), map[string]struct{}{object: {}, "": {}})
	if len(urls) != 1 || urls[""] != "" {
		t.Fatal("仅非空对象应生成签名链接")
	}
	checkBatchCDNURL(t, object, urls[object])
}

func TestSignedCDNURLsRedisBatches(t *testing.T) {
	client := db.RDB()
	if client == nil {
		t.Skip("批量签名测试需要配置独立测试 Redis")
	}
	setBatchCDNConfig(t)
	cdnCacheHookOnce.Do(func() { client.AddHook(cdnCacheHook{}) })

	runBatchCDN(t, map[string]struct{}{"": {}}, &cdnCacheCall{}, nil, nil)
	for _, size := range []int{1, 100} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			objects := make(map[string]struct{}, size)
			keys := make([]string, 0, size)
			for index := range size {
				object := "avatars/" + t.Name() + "/" + strconv.Itoa(index) + ".png"
				objects[object] = struct{}{}
				keys = append(keys, cdnSignatureCacheKey(cdnObjectPath(object)))
			}
			defer func() { _ = client.Del(t.Context(), keys...).Err() }()

			cold := runBatchCDN(t, objects, &cdnCacheCall{}, []string{"mget"}, []int{size})
			warm := runBatchCDN(t, objects, &cdnCacheCall{}, []string{"mget"}, nil)
			ttl, err := client.PTTL(t.Context(), keys[0]).Result()
			if err != nil || ttl <= time.Minute || ttl > config.Config.CDN.SigningCacheTTL {
				t.Fatal("批量写入未使用配置的有效期")
			}
			for object := range objects {
				if cold[object] != warm[object] {
					t.Fatal("重复读取未复用缓存签名")
				}
			}
		})
	}

	const hit, miss = "avatars/已缓存头像.png", "avatars/新头像.png"
	hitKey := cdnSignatureCacheKey(cdnObjectPath(hit))
	missKey := cdnSignatureCacheKey(cdnObjectPath(miss))
	defer func() { _ = client.Del(t.Context(), hitKey, missKey).Err() }()
	hitSignature := newCDNSignature(cdnObjectPath(hit))
	if err := client.Set(t.Context(), hitKey, hitSignature, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	objects := map[string]struct{}{hit: {}, miss: {}}
	timedOut := &cdnCacheCall{readErr: context.DeadlineExceeded}
	urls := runBatchCDN(t, objects, timedOut, []string{"mget"}, nil)
	if checkBatchCDNURL(t, hit, urls[hit]) == hitSignature {
		t.Fatal("读取失败应在本地签发")
	}
	failedWrite := &cdnCacheCall{beforeWrite: func() error {
		return errors.New("test write failed")
	}}
	urls = runBatchCDN(t, objects, failedWrite, []string{"mget"}, []int{1})
	if checkBatchCDNURL(t, hit, urls[hit]) != hitSignature ||
		!errors.Is(client.Get(t.Context(), missKey).Err(), redis.Nil) {
		t.Fatal("写入失败应保留命中签名并返回本地签名")
	}

	// 在读取未命中和流水线提交之间模拟其他请求率先写入。
	otherSignature := newCDNSignature(cdnObjectPath(miss))
	competingWrite := &cdnCacheCall{beforeWrite: func() error {
		return client.Set(t.Context(), missKey, otherSignature, time.Minute).Err()
	}}
	urls = runBatchCDN(t, objects, competingWrite, []string{"mget"}, []int{1})
	if checkBatchCDNURL(t, miss, urls[miss]) == otherSignature {
		t.Fatal("并发写入落败后应返回本地签名")
	}
	if value, err := client.Get(t.Context(), missKey).
		Result(); err != nil ||
		value != otherSignature {
		t.Fatal("并发写入覆盖了已缓存的签名")
	}
	for _, key := range []string{hitKey, missKey} {
		if ttl, err := client.PTTL(t.Context(), key).
			Result(); err != nil || ttl <= 0 ||
			ttl > time.Minute {
			t.Fatal("已有缓存签名的有效期被重置")
		}
	}
}

func setBatchCDNConfig(t *testing.T) {
	t.Helper()
	original := config.Config.CDN
	t.Cleanup(func() { config.Config.CDN = original })
	config.Config.CDN.Domain = "https://cdn.example.com"
	config.Config.CDN.PathPrefix = "/files"
	config.Config.CDN.Parameter = "eo-sign"
	config.Config.CDN.SigningKey = rand.Text()
	config.Config.CDN.SigningCacheTTL = 2 * time.Minute
}

func checkBatchCDNURL(t *testing.T, object, value string) string {
	t.Helper()
	target, err := url.Parse(value)
	if err != nil || target.Host != "cdn.example.com" || target.Path != "/files/"+object {
		t.Fatal("签名链接的域名或路径不正确")
	}
	signature := target.Query().Get("eo-sign")
	parts := strings.Split(signature, "-")
	if len(parts) != 4 || parts[2] != "0" {
		t.Fatal("签名格式不符合方式 A")
	}
	prefix := strings.Join(parts[:3], "-")
	expected := md5.Sum(
		[]byte(target.EscapedPath() + "-" + prefix + "-" + config.Config.CDN.SigningKey),
	) // #nosec G401 -- EdgeOne 方式 A。
	if parts[3] != hex.EncodeToString(expected[:]) {
		t.Fatal("签名没有覆盖实际请求路径")
	}
	return signature
}

func runBatchCDN(
	t *testing.T,
	objects map[string]struct{},
	call *cdnCacheCall,
	commands []string,
	pipeline []int,
) map[string]string {
	t.Helper()
	ctx := context.WithValue(t.Context(), cdnCacheCallKey{}, call)
	urls := SignedCDNURLs(ctx, objects)
	if !slices.Equal(call.commands, commands) || !slices.Equal(call.pipeline, pipeline) {
		t.Fatalf("Redis 命令和流水线大小不符：%v，%v", call.commands, call.pipeline)
	}
	for object := range objects {
		if object == "" {
			if _, exists := urls[object]; exists {
				t.Fatal("空对象不应生成链接")
			}
			continue
		}
		checkBatchCDNURL(t, object, urls[object])
	}
	return urls
}

type cdnCacheCallKey struct{}

type cdnCacheCall struct {
	commands    []string
	pipeline    []int
	readErr     error
	beforeWrite func() error
}

type cdnCacheHook struct{}

var cdnCacheHookOnce sync.Once

func (cdnCacheHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (cdnCacheHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		// 只统计签名缓存命令，连接握手可能沿用请求上下文。
		switch cmd.Name() {
		case "get", "mget", "set", "setnx":
		default:
			return next(ctx, cmd)
		}
		if call, ok := ctx.Value(cdnCacheCallKey{}).(*cdnCacheCall); ok {
			call.commands = append(call.commands, cmd.Name())
			if call.readErr != nil {
				return call.readErr
			}
		}
		return next(ctx, cmd)
	}
}

func (cdnCacheHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, commands []redis.Cmder) error {
		if call, ok := ctx.Value(cdnCacheCallKey{}).(*cdnCacheCall); ok {
			call.pipeline = append(call.pipeline, len(commands))
			if call.beforeWrite != nil {
				if err := call.beforeWrite(); err != nil {
					return err
				}
			}
		}
		return next(ctx, commands)
	}
}
