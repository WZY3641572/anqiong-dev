//go:build windows

package ai

import (
	"context"
	"os/exec"
	"syscall"
)

// newShellCommand runs a command through cmd.exe without letting os/exec
// re-quote the whole command as one MSVC-style argv element. cmd.exe does not
// understand backslash-escaped quotes, so exec.Command("cmd", "/C", command)
// turns `python3 -c "print(1)"` into `python3 -c \"print(1)\"` (Python then
// receives a literal leading quote and raises SyntaxError). Passing the raw
// command line through SysProcAttr.CmdLine preserves the agent's quoting while
// /d /s /c keeps cmd.exe's normal shell parsing.
func newShellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `cmd.exe /d /s /c "` + command + `"`,
	}
	return cmd
}
