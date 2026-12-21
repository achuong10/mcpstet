package guard

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var resumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

// group is a job object. Windows ends everything in it when its last handle
// closes, so the server cannot outlive this process, however that ends.
type group struct{ job windows.Handle }

func (g group) kill() { windows.TerminateJobObject(g.job, 1) }

// command prepares a program. Windows runs a batch file such as npx.cmd
// through cmd.exe, which has its own rules for quoting.
func command(path string, args []string) (*exec.Cmd, error) {
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".cmd" && ext != ".bat" {
		return exec.Command(path, args...), nil
	}
	if strings.ContainsAny(path, "\"%\r\n") {
		return nil, errors.New("the path of the batch file has a character that cannot be passed to it safely")
	}
	line := quote(path)
	for i, arg := range args {
		if strings.ContainsAny(arg, "\"%\r\n") {
			return nil, fmt.Errorf("argument %d has a quote, a percent sign or a line break, which cannot be passed to a batch file safely", i+1)
		}
		line += " " + quote(arg)
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	shell := filepath.Join(system, "cmd.exe")
	cmd := exec.Command(shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: quote(shell) + ` /d /s /v:off /c "` + line + `"`}
	return cmd, nil
}

// quote always quotes, so that cmd.exe reads & and | as text. A backslash
// before the closing quote would escape it in most programs.
func quote(s string) string {
	end := len(s) - len(strings.TrimRight(s, `\`))
	return `"` + s + strings.Repeat(`\`, end) + `"`
}

// startGroup starts the program suspended, so that nothing runs before it is
// in the job.
func startGroup(cmd *exec.Cmd) (group, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return group{}, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return group{}, err
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags = windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(job)
		return group{}, err
	}
	if err := adopt(job, cmd.Process.Pid); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		windows.CloseHandle(job)
		return group{}, fmt.Errorf("cannot control the server process: %w", err)
	}
	return group{job}, nil
}

func adopt(job windows.Handle, pid int) error {
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_SUSPEND_RESUME, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		return err
	}
	if status, _, _ := resumeProcess.Call(uintptr(process)); status != 0 {
		return windows.NTStatus(status)
	}
	return nil
}

// watchSignals does nothing. Windows ends the job together with this process.
func watchSignals(*process) {}
