//go:build windows

package main

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openConsole starts this test program as mcpstet in a console of its own.
func openConsole(t *testing.T, exe string, args ...string) (*console, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	var pc windows.Handle
	if err := windows.CreatePseudoConsole(windows.Coord{X: 80, Y: 24}, windows.Handle(inR.Fd()), windows.Handle(outW.Fd()), 0, &pc); err != nil {
		return nil, err
	}
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attributes.Delete()
	// The value is the handle itself, not a pointer to it.
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&pc)), unsafe.Sizeof(pc)); err != nil {
		return nil, err
	}
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	if err != nil {
		return nil, err
	}
	block := []uint16{}
	for _, v := range append(os.Environ(), slowly+"=1") {
		text, err := windows.UTF16FromString(v)
		if err != nil {
			return nil, err
		}
		block = append(block, text...)
	}
	block = append(block, 0)
	info := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	info.Cb = uint32(unsafe.Sizeof(info))
	// Without this the program would write to the output of the test.
	info.Flags = windows.STARTF_USESTDHANDLES
	var process windows.ProcessInformation
	err = windows.CreateProcess(nil, command, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, &block[0], nil, &info.StartupInfo, &process)
	if err != nil {
		return nil, err
	}
	windows.CloseHandle(process.Thread)
	inR.Close()
	outW.Close()

	c := &console{t: t, in: inW}
	done := make(chan struct{})
	go func() {
		c.read(outR)
		close(done)
	}()
	ended := false
	end := func() (code int) {
		if ended {
			return -1
		}
		ended = true
		if event, _ := windows.WaitForSingleObject(process.Process, 30_000); event != windows.WAIT_OBJECT_0 {
			windows.TerminateProcess(process.Process, 99)
			windows.WaitForSingleObject(process.Process, 5_000)
		}
		var exit uint32
		windows.GetExitCodeProcess(process.Process, &exit)
		// This writes what is left and closes the output.
		windows.ClosePseudoConsole(pc)
		<-done
		windows.CloseHandle(process.Process)
		inW.Close()
		outR.Close()
		return int(exit)
	}
	c.wait = end
	t.Cleanup(func() {
		if !ended {
			windows.TerminateProcess(process.Process, 99)
			end()
		}
	})
	return c, nil
}
