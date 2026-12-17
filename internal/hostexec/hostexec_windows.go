//go:build windows

package hostexec

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemPath is the PATH a tool gets: Windows' own folders only, so that
// it finds no other program (another FFmpeg, Deno or Python).
func systemPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32") + ";" + root
}

// run starts cmd suspended, puts it in a new Job Object that ends every
// process in it when closed, resumes it, and waits. When ctx ends, the
// whole job is terminated.
func run(ctx context.Context, cmd *exec.Cmd) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("hostexec: creating a job object: %w", err)
	}
	// Closing the last handle ends whatever is still running in the job:
	// a process the tool left behind, or all of it if Keepin exits.
	defer windows.CloseHandle(job)
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return fmt.Errorf("hostexec: setting the job object: %w", err)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := adopt(job, uint32(cmd.Process.Pid)); err != nil {
		// Never let a tool run outside its job.
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			windows.TerminateJobObject(job, 1)
		case <-done:
		}
	}()
	err = cmd.Wait()
	close(done)
	return err
}

// adopt assigns the suspended process to the job, then resumes it.
func adopt(job windows.Handle, pid uint32) error {
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return fmt.Errorf("hostexec: opening the tool process: %w", err)
	}
	defer windows.CloseHandle(p)
	if err := windows.AssignProcessToJobObject(job, p); err != nil {
		return fmt.Errorf("hostexec: assigning the tool to its job: %w", err)
	}
	return resume(pid)
}

// resume resumes the threads of a process created suspended.
func resume(pid uint32) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("hostexec: listing threads: %w", err)
	}
	defer windows.CloseHandle(snap)
	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	resumed := 0
	for err = windows.Thread32First(snap, &te); err == nil; err = windows.Thread32Next(snap, &te) {
		if te.OwnerProcessID != pid {
			continue
		}
		t, oerr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
		if oerr != nil {
			return fmt.Errorf("hostexec: opening the tool thread: %w", oerr)
		}
		_, rerr := windows.ResumeThread(t)
		windows.CloseHandle(t)
		if rerr != nil {
			return fmt.Errorf("hostexec: resuming the tool: %w", rerr)
		}
		resumed++
	}
	if resumed == 0 {
		return fmt.Errorf("hostexec: the tool has no thread to resume")
	}
	return nil
}
