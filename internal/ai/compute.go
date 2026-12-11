package ai

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// The platform runs on Windows and has no sandboxed shell for challenge tasks,
// so the model used to be limited to hand-written HTTP bodies: no encoding, no
// signing, no hashing, no way to extract a token from a 200KB response. That
// single limitation explains a large share of the "budget exhausted" failures.
//
// compute is the safe half of that gap: pure in-process transformations with no
// file, process or network access. Anything that would need a real shell still
// has to be expressed as explicit http_request calls.
func (r *Runner) registerCompute(reg *Registry) {
	reg.defs = append(reg.defs, toolDef("compute",
		"本地计算工具（不联网、不落盘）：编解码、哈希、HMAC、JWT 签发/解析、正则提取、随机串、JSON 取值。遇到需要 base64/URL/gzip 编码、伪造 JWT、算签名、从大响应里抠 token 时先用它，不要心算。",
		map[string]any{
			"op": map[string]any{"type": "string", "description": "操作名", "enum": []string{
				"base64_encode", "base64_decode", "base64url_encode", "base64url_decode",
				"url_encode", "url_decode", "hex_encode", "hex_decode",
				"md5", "sha1", "sha256", "sha512", "hmac_sha256", "gzip_b64",
				"jwt_sign", "jwt_decode", "regex_extract", "random", "json_get", "length",
			}},
			"input":   map[string]any{"type": "string", "description": "输入文本；jwt_sign 时为 claims JSON 字符串"},
			"key":     map[string]any{"type": "string", "description": "HMAC/JWT 密钥"},
			"alg":     map[string]any{"type": "string", "description": "JWT 算法：HS256(默认)/HS384/HS512/none"},
			"pattern": map[string]any{"type": "string", "description": "regex_extract 的 Go 正则，需含一个捕获组"},
			"group":   map[string]any{"type": "integer", "description": "regex_extract 取第几个捕获组，默认 1"},
			"length":  map[string]any{"type": "integer", "description": "random 生成长度，默认 16"},
			"charset": map[string]any{"type": "string", "description": "random 字符集，默认 a-zA-Z0-9"},
			"path":    map[string]any{"type": "string", "description": "json_get 的点路径，如 data.items.0.token"},
		}, []string{"op"}))
	reg.handlers["compute"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Op      string `json:"op"`
			Input   string `json:"input"`
			Key     string `json:"key"`
			Alg     string `json:"alg"`
			Pattern string `json:"pattern"`
			Group   int    `json:"group"`
			Length  int    `json:"length"`
			Charset string `json:"charset"`
			Path    string `json:"path"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数解析失败: " + err.Error(), false, ""
		}
		const maxInput = 2 << 20
		if len(in.Input) > maxInput {
			return "ERROR: 输入超过 2MB，请先截断", false, ""
		}
		out, err := runCompute(in.Op, in.Input, in.Key, in.Alg, in.Pattern, in.Group, in.Length, in.Charset, in.Path)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		return out, false, ""
	}
}

func runCompute(op, input, key, alg, pattern string, group, length int, charset, path string) (string, error) {
	switch op {
	case "base64_encode":
		return base64.StdEncoding.EncodeToString([]byte(input)), nil
	case "base64_decode":
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(input))
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(input))
		}
		if err != nil {
			return "", fmt.Errorf("base64 解码失败: %w", err)
		}
		return string(b), nil
	case "base64url_encode":
		return base64.RawURLEncoding.EncodeToString([]byte(input)), nil
	case "base64url_decode":
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(input), "="))
		if err != nil {
			return "", fmt.Errorf("base64url 解码失败: %w", err)
		}
		return string(b), nil
	case "url_encode":
		return url.QueryEscape(input), nil
	case "url_decode":
		s, err := url.QueryUnescape(input)
		if err != nil {
			return "", fmt.Errorf("URL 解码失败: %w", err)
		}
		return s, nil
	case "hex_encode":
		return hex.EncodeToString([]byte(input)), nil
	case "hex_decode":
		b, err := hex.DecodeString(strings.TrimSpace(input))
		if err != nil {
			return "", fmt.Errorf("hex 解码失败: %w", err)
		}
		return string(b), nil
	case "md5":
		sum := md5.Sum([]byte(input))
		return hex.EncodeToString(sum[:]), nil
	case "sha1":
		sum := sha1.Sum([]byte(input))
		return hex.EncodeToString(sum[:]), nil
	case "sha256":
		sum := sha256.Sum256([]byte(input))
		return hex.EncodeToString(sum[:]), nil
	case "sha512":
		sum := sha512.Sum512([]byte(input))
		return hex.EncodeToString(sum[:]), nil
	case "hmac_sha256":
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write([]byte(input))
		return hex.EncodeToString(mac.Sum(nil)), nil
	case "gzip_b64":
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write([]byte(input)); err != nil {
			return "", err
		}
		if err := zw.Close(); err != nil {
			return "", err
		}
		return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
	case "jwt_sign":
		return jwtSign(input, key, alg)
	case "jwt_decode":
		return jwtDecode(input)
	case "regex_extract":
		if pattern == "" {
			return "", fmt.Errorf("regex_extract 需要 pattern")
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return "", fmt.Errorf("正则编译失败: %w", err)
		}
		if group <= 0 {
			group = 1
		}
		all := re.FindAllStringSubmatch(input, 20)
		if len(all) == 0 {
			return "（无匹配）", nil
		}
		var lines []string
		for _, m := range all {
			if group < len(m) {
				lines = append(lines, m[group])
			} else if len(m) > 1 {
				lines = append(lines, m[1])
			}
		}
		if len(lines) == 0 {
			return "（匹配到但捕获组为空）", nil
		}
		return strings.Join(lines, "\n"), nil
	case "random":
		if length <= 0 {
			length = 16
		}
		if length > 512 {
			length = 512
		}
		if charset == "" {
			charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
		}
		buf := make([]byte, length)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		cs := []byte(charset)
		for i := range buf {
			buf[i] = cs[int(buf[i])%len(cs)]
		}
		return string(buf), nil
	case "json_get":
		return jsonGet(input, path)
	case "length":
		return strconv.Itoa(len([]rune(input))), nil
	}
	return "", fmt.Errorf("未知 op %q", op)
}

func jwtHash(alg string) (func() hash.Hash, error) {
	switch strings.ToUpper(alg) {
	case "", "HS256":
		return sha256.New, nil
	case "HS384":
		return sha512.New384, nil
	case "HS512":
		return sha512.New, nil
	}
	return nil, fmt.Errorf("不支持的算法 %q（支持 HS256/HS384/HS512/none）", alg)
}

func jwtSign(claimsJSON, secret, alg string) (string, error) {
	alg = strings.ToUpper(strings.TrimSpace(alg))
	if alg == "" {
		alg = "HS256"
	}
	header := fmt.Sprintf(`{"alg":"%s","typ":"JWT"}`, alg)
	payload := strings.TrimSpace(claimsJSON)
	if payload == "" {
		payload = "{}"
	}
	// Allow callers to pass an already-encoded payload by detecting a leading eyJ.
	if st, err := base64.RawURLEncoding.DecodeString(strings.Trim(payload, "=")); err == nil && strings.HasPrefix(string(st), "{") {
		payload = string(st)
	}
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	unsigned := enc(header) + "." + enc(payload)
	if alg == "NONE" {
		return unsigned + ".", nil
	}
	hf, err := jwtHash(alg)
	if err != nil {
		return "", err
	}
	mac := hmac.New(hf, []byte(secret))
	mac.Write([]byte(unsigned))
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func jwtDecode(token string) (string, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return "", fmt.Errorf("不是 JWT（应含 3 段，实际 %d 段）", len(parts))
	}
	dec := func(s string) string {
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
		if err != nil {
			return "(解码失败) " + s
		}
		return string(b)
	}
	out := "header: " + dec(parts[0]) + "\npayload: " + dec(parts[1])
	if len(parts) > 2 {
		out += "\nsignature: " + parts[2]
	}
	return out, nil
}

func jsonGet(input, path string) (string, error) {
	var v any
	if err := json.Unmarshal([]byte(input), &v); err != nil {
		return "", fmt.Errorf("输入不是合法 JSON: %w", err)
	}
	if strings.TrimSpace(path) == "" {
		b, _ := json.Marshal(v)
		return string(b), nil
	}
	cur := v
	for _, seg := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return "", fmt.Errorf("路径 %q 在 %q 处不存在", path, seg)
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return "", fmt.Errorf("路径 %q 的下标 %q 无效", path, seg)
			}
			cur = node[idx]
		default:
			return "", fmt.Errorf("路径 %q 在 %q 处无法继续下探", path, seg)
		}
	}
	switch val := cur.(type) {
	case string:
		return val, nil
	default:
		b, _ := json.Marshal(val)
		return string(b), nil
	}
}
