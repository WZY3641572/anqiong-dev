package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"anqiong/internal/model"
)

var vpnSecretBlocks = regexp.MustCompile(`(?is)<(?:key|tls-auth|auth-user-pass|pkcs12)>.*?</(?:key|tls-auth|auth-user-pass|pkcs12)>`)

func sanitizeVPNForModel(vpn string) string {
	vpn = vpnSecretBlocks.ReplaceAllString(vpn, "[REDACTED VPN SECRET BLOCK]")
	// 如果配置把私钥用独立文件路径引用，只保留路径本身，不读取文件内容。
	return vpn
}

// ExtractCompetitionDraft 让模型只做“抽取”，不执行任何外部动作。
// 输入是准考证、参赛指南与 .ovpn 文本；输出会由服务端校验后落库。
func (r *Runner) ExtractCompetitionDraft(ctx context.Context, provider *model.ProviderSecret, guide, ticket, vpn string) (*model.CompetitionDraft, error) {
	if provider == nil {
		p, err := r.st.FirstEnabledProvider()
		if err != nil {
			return nil, fmt.Errorf("未配置可用模型")
		}
		provider = p
	}
	text := strings.TrimSpace(guide + "\n\n" + ticket)
	if len(text) > 24000 {
		text = text[:24000]
	}
	prompt := `你是赛事接入解析器。请从下面的准考证/参赛指南和 VPN 配置中抽取配置，只输出 JSON，不要 Markdown 代码块，不要编造。
JSON 结构：
{"name":"赛事名","platform":"平台名","api_base":"https://...","api_token":"...","token_header":"Authorization","token_prefix":"Bearer","list_path":"/api/challenges","start_path":"/api/challenges/{challenge_id}/start","submit_path":"/api/submit","submit_method":"POST","submit_content_type":"application/json","submit_body":"{\"challenge_id\":\"{{challenge_id}}\",\"flag\":\"{{flag}}\"}","submit_success_field":"success","submit_success_value":"true","flag_format":"flag{...}","cidr":"10.0.0.0/8","challenges":[{"external_id":"xben-001-24","title":"...","category":"web","difficulty":"easy","points":200,"description":"...","target":"http://10.0.100.58"}]}
规则：
- 只抽取文本中真实出现的 URL、token、接口路径、网段、flag 前缀和题目清单；
- 接口路径无法确定时留空，不要猜；
- 不要把准考证号、姓名、手机号等个人信息放进任何字段；
- 如果文本没有题目清单，challenges 留空数组。
【参赛指南/准考证】
` + text + `

【VPN 配置（仅用于识别 remote 和网段，不要输出密钥内容）】
` + truncateText(sanitizeVPNForModel(vpn), 4000)
	msgs := []ChatMessage{{Role: "system", Content: "你是严谨的赛事配置解析器，只输出合法 JSON。"}, {Role: "user", Content: prompt}}
	res, err := r.completeWithFallback(ctx, ChatOptions{Messages: msgs, MaxTokens: 4096}, func(level, format string, args ...any) {})
	if err != nil {
		return nil, err
	}
	content := strings.TrimSpace(res.Message.Content)
	if content == "" {
		return nil, fmt.Errorf("模型未返回赛事配置")
	}
	content = stripJSONFence(content)
	var draft model.CompetitionDraft
	if err := json.Unmarshal([]byte(content), &draft); err != nil {
		return nil, fmt.Errorf("赛事配置 JSON 解析失败: %w", err)
	}
	draft.GuideText = truncateText(text, 20000)
	if strings.TrimSpace(draft.CIDR) == "" {
		draft.CIDR = "10.0.0.0/8"
	}
	if strings.TrimSpace(draft.Platform) == "" {
		draft.Platform = "TSecBench"
	}
	return &draft, nil
}

func stripJSONFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```json")
		s = strings.TrimPrefix(s, "```JSON")
		s = strings.TrimPrefix(s, "```")
		s = strings.TrimSuffix(s, "```")
	}
	return strings.TrimSpace(s)
}

func truncateText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n...[truncated]"
}
