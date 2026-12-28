package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"anqiong/internal/model"
	"anqiong/internal/scan"
)

const (
	defaultExecTimeout = 30 * time.Second
	maxExecTimeout     = 120 * time.Second
	maxExecOutput      = 64 * 1024
	maxFileRead        = 512 * 1024
	maxFileWrite       = 1024 * 1024
)

func execEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ANQIONG_EXEC_ENABLED"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

var (
	commandURLPattern  = regexp.MustCompile(`https?://[^\s'"<>]+`)
	commandIPv4Pattern = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
)

// validateCommandScope 在 shell 执行前拦截明显的越界 URL / IP。
// 它不是完整沙箱，但能把最常见的 "curl http://other-team" 挡在工具层。
func validateCommandScope(command string, scope *scan.Scope) error {
	if scope == nil {
		return nil
	}
	for _, raw := range commandURLPattern.FindAllString(command, -1) {
		raw = strings.TrimRight(raw, ".,;)]}")
		if err := scope.CheckURL(raw); err != nil {
			return fmt.Errorf("命令包含越界 URL %s: %w", raw, err)
		}
	}
	for _, raw := range commandIPv4Pattern.FindAllString(command, -1) {
		ip := net.ParseIP(raw)
		if ip == nil {
			continue
		}
		if err := scope.CheckHost(ip.String()); err != nil {
			return fmt.Errorf("命令包含越界地址 %s: %w", raw, err)
		}
	}
	return nil
}

func execAllowList() []string {
	raw := strings.TrimSpace(os.Getenv("ANQIONG_EXEC_ALLOW"))
	if raw == "" {
		raw = "sh,bash,curl,wget,python3,python,nmap,nc,ncat,ping,cat,ls,find,grep,sed,awk,base64,xxd,file,strings,objdump,readelf,openssl,jq,ffuf,sqlmap,nuclei,go,git,unzip,tar,echo"
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
			// Windows often invokes the same tool with an .exe suffix.
			if !strings.Contains(p, ".") {
				out = append(out, p+".exe")
			}
		}
	}
	return out
}

func commandAllowed(command string) (string, error) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", errors.New("命令为空")
	}
	first := strings.ToLower(filepath.Base(fields[0]))
	allowed := false
	for _, name := range execAllowList() {
		if first == name {
			allowed = true
			break
		}
	}
	if !allowed {
		return first, fmt.Errorf("命令 %q 不在 ANQIONG_EXEC_ALLOW 白名单内", first)
	}
	return first, nil
}

func taskWorkspace(cfgDataDir, taskID string) (string, error) {
	root := filepath.Join(cfgDataDir, "workspace")
	dir := filepath.Join(root, safeID(taskID))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	return dir, nil
}

// safeID keeps a task id from escaping the workspace root.
func safeID(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "task"
	}
	return b.String()
}

func workspacePath(dataDir, taskID, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("路径为空")
	}
	root, err := taskWorkspace(dataDir, taskID)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(raw)
	if filepath.IsAbs(clean) {
		return "", errors.New("只允许工作区内的相对路径")
	}
	full := filepath.Join(root, clean)
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("路径越界")
	}
	return full, nil
}

func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + "\n…（输出已截断）"
}

// registerExecTools adds the execution primitives that turn the platform from
// a scanner into an agent that can actually build and run a proof of concept.
// The tools are only registered for competition tasks and only work when
// ANQIONG_EXEC_ENABLED is explicitly set. The shipped competition container
// sets it, so the normal analyst workstation keeps its historical safety
// posture.
func (r *Runner) registerExecTools(reg *Registry, scope *scan.Scope, task *model.Task, intentGate func(string) error, logf func(level, format string, args ...any)) {
	if task.Options.CompetitionID == "" || r.cfg == nil {
		return
	}
	// A tool schema advertised to the model is a standing invitation to call it.
	// Run 81241 (v4.11.8, Windows host without isolation) showed the model
	// repeatedly calling exec_command even after being told it was disabled:
	// pace-24 issued the same blocked call 4 times in a row. Keep the handlers
	// registered for direct/legacy calls (returning the precise disabled error),
	// but only advertise execution/file schemas when the isolated workspace is
	// actually enabled. jsfuck_payload and scope_check remain available.
	execOn := execEnabled()
	if execOn {
		reg.defs = append(reg.defs, toolDef("exec_command",
			"在隔离工作区执行受控 shell 命令（仅赛事任务，需服务端开启 ANQIONG_EXEC_ENABLED=true）。适合运行 curl/nmap/python3/pwntools/sqlmap/ffuf 等。命令首词必须在白名单内；输出最多 64KB，超时默认 30 秒。",
			map[string]any{
				"command": map[string]any{"type": "string", "description": "完整 shell 命令"},
				"timeout": map[string]any{"type": "integer", "description": "秒，5-120，默认 30"},
				"cwd":     map[string]any{"type": "string", "description": "工作区内相对目录，可留空"},
				"intent_id": map[string]any{"type": "string",
					"description": "本任务已有 Planner 意图时必填；先 start_intent"},
			}, []string{"command"}))
	}
	reg.handlers["exec_command"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Command  string `json:"command"`
			Timeout  int    `json:"timeout"`
			Cwd      string `json:"cwd"`
			IntentID string `json:"intent_id"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if err := intentGate(in.IntentID); err != nil {
			return "ERROR: 能力闸门: " + err.Error(), false, ""
		}
		if err := validateCommandScope(in.Command, scope); err != nil {
			return "ERROR: 网络范围拒绝: " + err.Error(), false, ""
		}
		if !execEnabled() {
			return "ERROR: 当前主机未启用隔离命令执行（ANQIONG_EXEC_ENABLED 未开启）；不要再次调用 exec_command/read_file/write_file，请改用 http_request/http_raw/run_checks/path_scan/port_scan 或 compute 完成验证。", false, ""
		}
		first, err := commandAllowed(in.Command)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if in.Timeout <= 0 {
			in.Timeout = int(defaultExecTimeout / time.Second)
		}
		if in.Timeout < 5 {
			in.Timeout = 5
		}
		if in.Timeout > int(maxExecTimeout/time.Second) {
			in.Timeout = int(maxExecTimeout / time.Second)
		}
		dir, err := taskWorkspace(r.cfg.DataDir, task.ID)
		if err != nil {
			return "ERROR: 工作区不可用: " + err.Error(), false, ""
		}
		if strings.TrimSpace(in.Cwd) != "" {
			sub, err := workspacePath(r.cfg.DataDir, task.ID, in.Cwd)
			if err != nil {
				return "ERROR: " + err.Error(), false, ""
			}
			info, statErr := os.Stat(sub)
			if statErr != nil || !info.IsDir() {
				return "ERROR: cwd 不存在或不是目录", false, ""
			}
			dir = sub
		}
		runCtx, cancel := context.WithTimeout(ctx, time.Duration(in.Timeout)*time.Second)
		defer cancel()
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(runCtx, "cmd", "/C", in.Command)
		} else {
			cmd = exec.CommandContext(runCtx, "/bin/sh", "-c", in.Command)
		}
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"ANQIONG_TASK_ID="+task.ID,
			"ANQIONG_WORKSPACE="+dir,
		)
		start := time.Now()
		out, runErr := cmd.CombinedOutput()
		elapsed := time.Since(start)
		if runErr != nil && len(out) == 0 {
			out = []byte("命令执行失败: " + runErr.Error())
		}
		text := truncateUTF8(string(out), maxExecOutput)
		if logf != nil {
			logf("exec", "$ %s\n%s", in.Command, truncateUTF8(text, 4096))
		}
		if runCtx.Err() == context.DeadlineExceeded {
			return fmt.Sprintf("TIMEOUT（%s，首词 %s）\n%s", elapsed.Round(time.Millisecond), first, text), false, ""
		}
		if runErr != nil {
			return fmt.Sprintf("EXIT ERROR: %v（%s）\n%s", runErr, elapsed.Round(time.Millisecond), text), false, ""
		}
		return fmt.Sprintf("OK（%s）\n%s", elapsed.Round(time.Millisecond), text), false, ""
	}

	reg.defs = append(reg.defs, toolDef("jsfuck_payload",
		"返回一个可执行的 JSFuck 代码，效果是 alert('XSS')，只含 []()!+（10681 字节）。若它被插入到 JS 字符串（例如 var name = \"...\"），需要在前面拼 \";、后面拼 ;// 先闭合字符串；若直接作为脚本执行则不需要。提交后检查 HTTP 响应里的 FLAG{...}。",
		map[string]any{}, nil))
	reg.handlers["jsfuck_payload"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		return jsfuckAlertXSS, false, ""
	}

	if execOn {
		reg.defs = append(reg.defs, toolDef("read_file",
			"读取赛事任务工作区内的文本/二进制文件（最大 512KB），返回内容；二进制以 base64 返回。",
			map[string]any{"path": map[string]any{"type": "string", "description": "工作区相对路径"},
				"intent_id": map[string]any{"type": "string"}},
			[]string{"path"}))
	}
	reg.handlers["read_file"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if !execEnabled() {
			return "ERROR: 文件工具未启用（ANQIONG_EXEC_ENABLED）", false, ""
		}
		full, err := workspacePath(r.cfg.DataDir, task.ID, in.Path)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if len(data) > maxFileRead {
			data = data[:maxFileRead]
		}
		if utf8.Valid(data) && !strings.ContainsRune(string(data), 0) {
			return truncateUTF8(string(data), maxFileRead), false, ""
		}
		return "BASE64\n" + base64.StdEncoding.EncodeToString(data), false, ""
	}

	if execOn {
		reg.defs = append(reg.defs, toolDef("write_file",
			"写入赛事任务工作区文件（最大 1MB），用于生成 POC、字典、上传载荷。支持 text 或 base64 编码。",
			map[string]any{
				"path":      map[string]any{"type": "string", "description": "工作区相对路径"},
				"content":   map[string]any{"type": "string"},
				"encoding":  map[string]any{"type": "string", "enum": []string{"text", "base64"}},
				"intent_id": map[string]any{"type": "string"},
			}, []string{"path", "content"}))
	}
	reg.handlers["write_file"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Path     string `json:"path"`
			Content  string `json:"content"`
			Encoding string `json:"encoding"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数错误", false, ""
		}
		if !execEnabled() {
			return "ERROR: 文件工具未启用（ANQIONG_EXEC_ENABLED）", false, ""
		}
		var data []byte
		var err error
		if strings.EqualFold(in.Encoding, "base64") {
			data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(in.Content))
			if err != nil {
				return "ERROR: base64 解码失败: " + err.Error(), false, ""
			}
		} else {
			data = []byte(in.Content)
		}
		if len(data) > maxFileWrite {
			return "ERROR: 文件超过 1MB 限制", false, ""
		}
		full, err := workspacePath(r.cfg.DataDir, task.ID, in.Path)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if err := os.WriteFile(full, data, 0o640); err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		if logf != nil {
			logf("exec", "写入文件 %s（%d 字节）", in.Path, len(data))
		}
		return fmt.Sprintf("OK 写入 %s（%d 字节）", in.Path, len(data)), false, ""
	}

	// A separate scope check tool lets an agent validate a newly discovered
	// target without attempting a request; this is useful for dynamic targets.
	reg.defs = append(reg.defs, toolDef("scope_check",
		"检查 URL 或主机是否在当前赛事授权范围内，不发送任何流量。",
		map[string]any{
			"url":  map[string]any{"type": "string"},
			"host": map[string]any{"type": "string"},
		}, nil))
	reg.handlers["scope_check"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			URL  string `json:"url"`
			Host string `json:"host"`
		}
		_ = json.Unmarshal(args, &in)
		if strings.TrimSpace(in.URL) != "" {
			if err := scope.CheckURL(in.URL); err != nil {
				return "DENY: " + err.Error(), false, ""
			}
			return "ALLOW: " + in.URL, false, ""
		}
		if strings.TrimSpace(in.Host) != "" {
			if err := scope.CheckHost(in.Host); err != nil {
				return "DENY: " + err.Error(), false, ""
			}
			return "ALLOW: " + in.Host, false, ""
		}
		return "ERROR: 需要 url 或 host", false, ""
	}
}
