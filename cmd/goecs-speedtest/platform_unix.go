//go:build !windows

package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func protect(data []byte) ([]byte, error)   { return data, nil }
func unprotect(data []byte) ([]byte, error) { return data, nil }
func tryLock(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return errRunning
	}
	return err
}
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func interfaceKind(i net.Interface) string {
	if _, err := os.Stat(filepath.Join("/sys/devices/virtual/net", i.Name)); err == nil {
		return "虚拟"
	}
	if _, err := os.Stat(filepath.Join("/sys/class/net", i.Name, "device")); err == nil {
		return "物理"
	}
	return "其他"
}

func (p *profile) autostart(enable bool) error {
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	name := "goecs-speedtest-" + p.ID + ".service"
	dir := filepath.Join(config, "systemd", "user")
	path := filepath.Join(dir, name)
	reload := func() error { return exec.Command("systemctl", "--user", "daemon-reload").Run() }
	if !enable {
		if err = exec.Command("systemctl", "--user", "disable", name).Run(); err != nil {
			return err
		}
		if err = os.Remove(path); err != nil {
			return err
		}
		return reload()
	}
	if p.finished() {
		return errors.New("计划已经结束")
	}
	if err = exec.Command("systemctl", "--user", "show", "-p", "Version").Run(); err != nil {
		return errors.New("无法连接用户级 systemd，请使用 --background")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	exe := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%", "$", "$$").Replace(p.executable())
	if strings.ContainsAny(exe, "\n\r") {
		return errors.New("无效的程序目录")
	}
	unit := "[Unit]\nDescription=GoECS speed test client\n[Service]\nExecStart=\"" + exe + "\" --worker\nRestart=on-failure\nRestartSec=30\nRestartPreventExitStatus=1 130\n[Install]\nWantedBy=default.target\n"
	if err = writePrivate(path, []byte(unit)); err != nil {
		return err
	}
	if err = reload(); err != nil {
		return errors.New("无法连接用户级 systemd，请使用 --background")
	}
	return exec.Command("systemctl", "--user", "enable", name).Run()
}
