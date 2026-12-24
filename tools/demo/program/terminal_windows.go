package main

import (
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// demoTerminal runs a program in a console of its own, since guard on asks only a person at
// a terminal. What is typed comes from standard input, and what it shows goes to standard
// output, with the codes of a terminal.
func demoTerminal(columns, rows int, command []string) (int, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	var pc windows.Handle
	if err := windows.CreatePseudoConsole(windows.Coord{X: int16(columns), Y: int16(rows)}, windows.Handle(inR.Fd()), windows.Handle(outW.Fd()), 0, &pc); err != nil {
		return 0, err
	}
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer attributes.Delete()
	// The value is the handle itself, not a pointer to it.
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&pc)), unsafe.Sizeof(pc)); err != nil {
		return 0, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(command))
	if err != nil {
		return 0, err
	}
	info := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	info.Cb = uint32(unsafe.Sizeof(info))
	info.Flags = windows.STARTF_USESTDHANDLES
	var process windows.ProcessInformation
	if err := windows.CreateProcess(nil, line, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &info.StartupInfo, &process); err != nil {
		return 0, err
	}
	windows.CloseHandle(process.Thread)
	inR.Close()
	outW.Close()
	shown := make(chan struct{})
	go func() { io.Copy(os.Stdout, outR); close(shown) }()
	go io.Copy(inW, os.Stdin)
	if event, err := windows.WaitForSingleObject(process.Process, 60_000); event != windows.WAIT_OBJECT_0 {
		windows.TerminateProcess(process.Process, 99)
		return 99, err
	}
	var code uint32
	windows.GetExitCodeProcess(process.Process, &code)
	// This writes what is left and closes the output.
	windows.ClosePseudoConsole(pc)
	<-shown
	return int(code), nil
}
