package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/term"
)

func runManagement(ctx context.Context, args []string, in *os.File, out io.Writer) error {
	flags := flag.NewFlagSet("nsm -manage", flag.ContinueOnError)
	flags.SetOutput(out)
	settings := flags.String("settings", "/var/lib/nodesub/settings.json", "服务使用的状态文件")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *settings == "" {
		return errors.New("用法为 nsm -manage [-settings FILE]")
	}
	path, err := filepath.Abs(*settings)
	if err != nil {
		return err
	}
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("请在交互式终端运行 nsm -manage")
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return fmt.Errorf("设置终端模式失败：%w", err)
	}
	defer term.Restore(fd, state)
	terminal := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{in, out}, "请选择 [0-1] ")
	instance := app{settingsPath: path}
	result := make(chan error, 1)
	go func() { result <- runManagementMenu(terminal, instance.administratorPath()) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-result:
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
}

func runManagementMenu(terminal *term.Terminal, path string) error {
	for {
		if _, err := fmt.Fprintln(terminal, "NodesSubManage 管理菜单\n1. 强制重置管理员密码\n0. 退出"); err != nil {
			return err
		}
		choice, err := terminal.ReadLine()
		if err != nil {
			return err
		}
		switch strings.TrimSpace(choice) {
		case "0":
			return nil
		case "1":
			err := resetAdministratorPassword(terminal, path)
			if err == nil {
				_, err := fmt.Fprintln(terminal, "管理员密码已重置。请启动服务后用新密码登录。")
				return err
			}
			if errors.Is(err, io.EOF) {
				return err
			}
			if _, err := fmt.Fprintln(terminal, err); err != nil {
				return err
			}
		default:
			if _, err := fmt.Fprintln(terminal, "请输入 1 或 0。"); err != nil {
				return err
			}
		}
	}
}

func resetAdministratorPassword(terminal *term.Terminal, path string) error {
	lock, err := lockAdministrator(path, false)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errors.New("服务正在运行或已有重置操作，请先停止服务并结束其他重置后重试。")
	}
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("未找到此实例的凭据锁。请确认状态文件路径并先启动新版服务一次：%w", err)
	}
	if err != nil {
		return fmt.Errorf("无法锁定管理员凭据：%w", err)
	}
	defer lock.Close()

	credentials, err := readAdministrator(path)
	if err != nil {
		return fmt.Errorf("无法读取管理员凭据：%w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("无法读取管理员凭据文件属性：%w", err)
	}
	password, err := terminal.ReadPassword("新密码：")
	if err != nil {
		return err
	}
	if !validAdminPassword(password) {
		return errors.New(adminPasswordRules)
	}
	confirmation, err := terminal.ReadPassword("确认新密码：")
	if err != nil {
		return err
	}
	if password != confirmation {
		return errors.New("两次输入的新密码不一致。")
	}
	if err := credentials.setPassword(password); err != nil {
		return fmt.Errorf("无法计算密码哈希：%w", err)
	}
	credentials.rotateSessionKey()
	if err := writeJSONFile(path, credentials, false, info.Sys().(*syscall.Stat_t)); err != nil {
		return fmt.Errorf("无法保存管理员凭据：%w", err)
	}
	return nil
}
