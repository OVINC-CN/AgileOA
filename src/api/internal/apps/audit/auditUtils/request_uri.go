package auditUtils

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var escapedUTF8 = regexp.MustCompile(
	`(?i)%[cd][0-9a-f]%[89ab][0-9a-f]|%e[0-9a-f](%[89ab][0-9a-f]){2}|` +
		`%f[0-4](%[89ab][0-9a-f]){3}`,
)

// RequestURI 保存实际路径和业务查询参数，保留顺序及重复值。
func RequestURI(target *url.URL) string {
	// 只保留请求路径和查询参数，忽略凭据及无法安全解析名称的参数。
	query := []string{}
	for field := range strings.SplitSeq(target.RawQuery, "&") {
		key, _, _ := strings.Cut(field, "=")
		name, err := url.QueryUnescape(key)
		if err != nil || strings.Contains(field, ";") || CredentialName(name) {
			continue
		}
		switch strings.ToLower(name) {
		case "sign", "code", "otp", "auth", "passwd",
			"challenge_id", "captcha_ticket", "captcha_randstr":
			continue
		}
		query = append(query, field)
	}
	request := url.URL{
		Path:       target.Path,
		RawPath:    target.RawPath,
		RawQuery:   strings.Join(query, "&"),
		ForceQuery: target.ForceQuery,
	}

	// 直接保存中文等可见多字节字符，保留 ASCII 转义和异常编码。
	return escapedUTF8.ReplaceAllStringFunc(request.RequestURI(), func(encoded string) string {
		decoded, _ := url.PathUnescape(encoded)
		character, size := utf8.DecodeRuneInString(decoded)
		if size != len(decoded) || !unicode.IsGraphic(character) || unicode.IsSpace(character) {
			return encoded
		}
		return decoded
	})
}

// CredentialName 判断审计字段名是否包含凭据标识。
func CredentialName(name string) bool {
	name = strings.ToLower(name)
	for _, forbidden := range []string{
		"password", "token", "credential", "secret", "cookie", "authorization", "signature",
	} {
		// secretary 表示书记，不能将其中的 secret 子串误判为密钥字段。
		candidate := name
		if forbidden == "secret" {
			candidate = strings.ReplaceAll(candidate, "secretary", "")
		}
		if strings.Contains(candidate, forbidden) {
			return true
		}
	}
	return name == "key" || name == "sig" || name == "session" || name == "apikey" ||
		strings.HasSuffix(name, "_key")
}
