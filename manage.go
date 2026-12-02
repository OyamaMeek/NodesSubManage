package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

const managementSettingsPath = "/var/lib/nodesub/settings.json"
const managementServiceUnit = "nodesub.service"

func runManagement(ctx context.Context, args []string, in *os.File, out io.Writer) error {
	flags := flag.NewFlagSet("nsm -manage", flag.ContinueOnError)
	flags.SetOutput(out)
	settings := flags.String("settings", managementSettingsPath, "服务使用的状态文件")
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
	}{in, out}, "")
	instance := app{settingsPath: path}
	result := make(chan error, 1)
	go func() {
		result <- runManagementMenu(ctx, terminal, instance.administratorPath(), path == managementSettingsPath)
	}()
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

func runManagementMenu(ctx context.Context, terminal *term.Terminal, path string, manageService bool) error {
	options := "1. 强制重置管理员密码\n0. 退出菜单"
	invalidChoice := "请输入 0 或 1。"
	terminal.SetPrompt("请选择 [0-1] ")
	if manageService {
		options = "1. 强制重置管理员密码\n2. 启动服务\n3. 停止服务\n0. 退出菜单"
		invalidChoice = "请输入 0、1、2 或 3。"
		terminal.SetPrompt("请选择 [0-3] ")
	}
	for {
		status := "自定义实例（请使用实例的启动方式查询和启停）"
		if manageService {
			status = managementServiceStatus(ctx)
		}
		if _, err := fmt.Fprintf(terminal, "NodesSubManage 管理菜单\n服务状态：%s\n%s\n", status, options); err != nil {
			return err
		}
		choice, err := terminal.ReadLine()
		if err != nil {
			return err
		}
		choice = strings.TrimSpace(choice)
		message := invalidChoice
		switch {
		case choice == "0":
			return nil
		case choice == "1":
			err := resetAdministratorPassword(terminal, path)
			if errors.Is(err, io.EOF) {
				return err
			}
			message = "管理员密码已重置。请启动服务后用新密码登录。"
			if err != nil {
				message = err.Error()
			}
		case manageService && (choice == "2" || choice == "3"):
			action, label := "start", "启动服务"
			if choice == "3" {
				action, label = "stop", "停止服务"
			}
			_, err := runManagementSystemctl(ctx, action)
			if err == nil {
				continue
			}
			message = fmt.Sprintf("%s失败：%v", label, err)
		}
		if _, err := fmt.Fprintln(terminal, message); err != nil {
			return err
		}
	}
}

func managementServiceStatus(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := runManagementSystemctl(ctx, "show", "--property=LoadState", "--property=ActiveState")
	var loadState, activeState string
	for line := range strings.SplitSeq(output, "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "LoadState":
			loadState = value
		case "ActiveState":
			activeState = value
		}
	}
	if loadState == "not-found" {
		return "未安装（找不到 " + managementServiceUnit + "）"
	}
	if err != nil {
		return fmt.Sprintf("无法查询（%v）", err)
	}
	switch activeState {
	case "active":
		return "运行中"
	case "inactive":
		return "已停止"
	case "activating":
		return "启动中"
	case "deactivating":
		return "停止中"
	case "failed":
		return "故障"
	case "":
		return "无法查询（systemd 未返回服务状态）"
	default:
		return activeState
	}
}

func runManagementSystemctl(ctx context.Context, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "systemctl", append(append([]string{"--no-ask-password"}, args...), managementServiceUnit)...)
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		return string(output), ctx.Err()
	}
	if err != nil && strings.TrimSpace(string(output)) != "" {
		return string(output), fmt.Errorf("%w：%s", err, strings.TrimSpace(string(output)))
	}
	return string(output), err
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
