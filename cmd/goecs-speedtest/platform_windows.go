package main

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protect(data []byte) ([]byte, error)   { return userSecret(data, true) }
func unprotect(data []byte) ([]byte, error) { return userSecret(data, false) }

// Use the interactive user's DPAPI scope, never machine-wide protection.
func userSecret(data []byte, seal bool) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(data)), Data: unsafe.SliceData(data)}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return bytes.Clone(unsafe.Slice(out.Data, out.Size)), nil
}
func tryLock(f *os.File) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})

	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errRunning
	}
	return err
}
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}
}

func interfaceKind(i net.Interface) string {
	row := windows.MibIfRow2{InterfaceIndex: uint32(i.Index)}
	if windows.GetIfEntry2Ex(0, &row) != nil {
		return "其他"
	}
	if row.InterfaceAndOperStatusFlags&1 != 0 {
		return "物理"
	}
	return "虚拟"
}

func (p *profile) autostart(enable bool) error {
	if enable && p.finished() {
		return errors.New("计划已经结束")
	}
	script := "$ErrorActionPreference='Stop'; $task='GoECS-Speedtest-'+$env:GOECS_PROFILE; "
	if enable {
		script += "$user=[Security.Principal.WindowsIdentity]::GetCurrent().Name; " +
			"$action=New-ScheduledTaskAction -Execute $env:GOECS_CLIENT -Argument '--worker'; " +
			"$trigger=New-ScheduledTaskTrigger -AtLogOn -User $user; " +
			"$principal=New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited; " +
			"$settings=New-ScheduledTaskSettingsSet -MultipleInstances IgnoreNew -ExecutionTimeLimit ([timespan]::Zero) -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1); " +
			"Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null"
	} else {
		script += "Unregister-ScheduledTask -TaskName $task -Confirm:$false"
	}
	path := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(path, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "GOECS_PROFILE="+p.ID, "GOECS_CLIENT="+p.executable())
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if cmd.Run() != nil {
		return errors.New("无法更改当前用户的登录任务，请检查任务计划程序权限")
	}
	return nil
}
