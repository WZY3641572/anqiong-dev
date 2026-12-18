// Package selfcheck 校验黯穹在目标运行环境中的可运行性：工具链、数据目录、
// 赛事环境变量。用于镜像构建验收、容器 HEALTHCHECK 与 `anqiong --selfcheck`。
package selfcheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

type ToolCheck struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Found    bool   `json:"found"`
	Path     string `json:"path,omitempty"`
}

type Report struct {
	OK              bool        `json:"ok"`
	Version         string      `json:"version"`
	GOOS            string      `json:"goos"`
	DataDir         string      `json:"data_dir"`
	DataDirWritable bool        `json:"data_dir_writable"`
	Tools           []ToolCheck `json:"tools"`
	MissingRequired []string    `json:"missing_required,omitempty"`
	EnvWarnings     []string    `json:"env_warnings,omitempty"`
	CheckedAt       string      `json:"checked_at"`
}

type toolSpec struct {
	name     string
	alts     []string
	required bool
}

var tools = []toolSpec{
	{name: "bash", alts: []string{"sh"}, required: true},
	{name: "python3", alts: []string{"python"}, required: true},
	{name: "curl", required: true},
	// 正赛容器禁外网，以下工具必须在构建镜像时离线装好。
	{name: "nmap"}, {name: "jq"}, {name: "sqlmap"}, {name: "ffuf"}, {name: "nuclei"},
	{name: "file"}, {name: "strings"}, {name: "objdump"}, {name: "gdb"}, {name: "r2"},
	{name: "nc"}, {name: "openssl"}, {name: "git"},
}

// Run 同步执行自检。默认使用系统 PATH 与 os.Getenv。
func Run(version, dataDir string) Report {
	return run(version, dataDir, exec.LookPath, os.Getenv)
}

func run(version, dataDir string, lookPath func(string) (string, error), getenv func(string) string) Report {
	if dataDir == "" {
		dataDir = getenv("ANQIONG_DATA_DIR")
	}
	if dataDir == "" {
		dataDir = "data"
	}
	rep := Report{Version: version, GOOS: runtime.GOOS, DataDir: dataDir, OK: true, CheckedAt: time.Now().Format(time.RFC3339)}
	// 数据目录可写检查（创建并写一个临时文件后删除）。
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		rep.DataDirWritable = false
	} else {
		tmp, err := os.CreateTemp(dataDir, ".selfcheck-*")
		if err == nil {
			name := tmp.Name()
			_, werr := tmp.WriteString("ok")
			_ = tmp.Close()
			_ = os.Remove(name)
			rep.DataDirWritable = werr == nil
		}
	}
	if !rep.DataDirWritable {
		rep.OK = false
	}
	for _, spec := range tools {
		tc := ToolCheck{Name: spec.name, Required: spec.required}
		if p, err := lookPath(spec.name); err == nil {
			tc.Found, tc.Path = true, p
		} else {
			for _, alt := range spec.alts {
				if p, err := lookPath(alt); err == nil {
					tc.Found, tc.Path = true, p
					break
				}
			}
		}
		if !tc.Found && spec.required {
			rep.MissingRequired = append(rep.MissingRequired, spec.name)
			rep.OK = false
		}
		rep.Tools = append(rep.Tools, tc)
	}
	for _, k := range []string{"ARENA_SCHEDULER_BASE_URL", "ARENA_MODEL_BASE_URL", "ARENA_MODEL_API_KEY", "ARENA_MODEL_ID"} {
		if getenv(k) == "" {
			rep.EnvWarnings = append(rep.EnvWarnings, k+" 未设置（arena 启动前需由平台注入）")
		}
	}
	// 仅用于保证 filepath 在 Windows/Linux 都被引用（数据目录绝对化便于日志阅读）。
	if abs, err := filepath.Abs(dataDir); err == nil {
		rep.DataDir = abs
	}
	return rep
}
