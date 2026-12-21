//go:build !windows

package guard

import (
	"context"
	"os/exec"
	"runtime"
)

func notifyCommand(ctx context.Context, text string) (*exec.Cmd, error) {
	if runtime.GOOS == "darwin" {
		return exec.CommandContext(ctx, "/usr/bin/osascript", "-e", replaceText(`display notification "TEXT" with title "MCPstet"`, text)), nil
	}
	return exec.CommandContext(ctx, "notify-send", "--app-name=MCPstet", "MCPstet", text), nil
}
