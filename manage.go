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
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

var managementSettingsPath = "/var/lib/nodesub/settings.json"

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
	input, err := newInterruptibleFileReader(ctx, in)
	if err != nil {
		return fmt.Errorf("初始化终端输入失败：%w", err)
	}
	defer input.Close()
	terminal := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{input, out}, "")
	instance := app{settingsPath: path}
	err = runManagementMenu(ctx, terminal, instance.administratorPath(), path == managementSettingsPath)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

type interruptibleFileReader struct {
	ctx       context.Context
	file      *os.File
	wakeR     *os.File
	wakeW     *os.File
	stop      func() bool
	closeWake sync.Once
}

func newInterruptibleFileReader(ctx context.Context, file *os.File) (*interruptibleFileReader, error) {
	wakeR, wakeW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	reader := &interruptibleFileReader{
		ctx:   ctx,
		file:  file,
		wakeR: wakeR,
		wakeW: wakeW,
	}
	reader.stop = context.AfterFunc(ctx, func() {
		reader.closeWake.Do(func() { _ = wakeW.Close() })
	})
	return reader, nil
}

func (r *interruptibleFileReader) Close() {
	r.stop()
	r.closeWake.Do(func() { _ = r.wakeW.Close() })
	_ = r.wakeR.Close()
}

func (r *interruptibleFileReader) Read(p []byte) (int, error) {
	fds := []unix.PollFd{
		{Fd: int32(r.file.Fd()), Events: unix.POLLIN},
		{Fd: int32(r.wakeR.Fd()), Events: unix.POLLIN},
	}
	for {
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
		fds[0].Revents = 0
		fds[1].Revents = 0
		_, err := unix.Poll(fds, -1)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
		if fds[1].Revents != 0 {
			if err := r.ctx.Err(); err != nil {
				return 0, err
			}
			return 0, io.EOF
		}
		if fds[0].Revents != 0 {
			return r.file.Read(p)
		}
	}
}

func runManagementMenu(ctx context.Context, terminal *term.Terminal, path string, manageService bool) error {
	options := "1. 强制重置管理员密码\n0. 退出菜单"
	invalidChoice := "请输入 0 或 1。"
	prompt := "请选择 [0-1] "
	if manageService {
		options = "1. 强制重置管理员密码\n2. 启动服务\n3. 停止服务\n0. 退出菜单"
		invalidChoice = "请输入 0、1、2 或 3。"
		prompt = "请选择 [0-3] "
	}
	for {
		status := "自定义实例（请使用实例的启动方式查询和启停）"
		if manageService {
			status = managementServiceStatus(ctx)
		}
		if _, err := fmt.Fprintf(terminal, "NodesSubManage 管理菜单\n服务状态：%s\n%s\n", status, options); err != nil {
			return err
		}
		terminal.SetPrompt(prompt)
		choice, err := terminal.ReadLine()
		terminal.SetPrompt("")
		if err != nil {
			return err
		}
		choice = strings.TrimSpace(choice)
		message := invalidChoice
		switch {
		case choice == "0":
			return nil
		case choice == "1":
			var err error
			message, err = resetManagedAdministratorPassword(ctx, terminal, path, manageService)
			if err != nil {
				return err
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

func managementServiceState(ctx context.Context) (loadState, activeState string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := runManagementSystemctl(ctx, "show", "--property=LoadState", "--property=ActiveState")
	for line := range strings.SplitSeq(output, "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "LoadState":
			loadState = value
		case "ActiveState":
			activeState = value
		}
	}
	return loadState, activeState, err
}

func managementServiceNeedsStop(loadState, activeState string, err error) bool {
	if err != nil || loadState == "not-found" {
		return false
	}
	switch activeState {
	case "active", "activating", "reloading":
		return true
	default:
		return false
	}
}

func managementServiceStatus(ctx context.Context) string {
	loadState, activeState, err := managementServiceState(ctx)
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

func resetManagedAdministratorPassword(ctx context.Context, terminal *term.Terminal, path string, manageService bool) (string, error) {
	stoppedService := false
	if manageService {
		loadState, activeState, err := managementServiceState(ctx)
		if managementServiceNeedsStop(loadState, activeState, err) {
			if _, err := fmt.Fprintln(terminal, "正在停止服务..."); err != nil {
				return "", err
			}
			if _, err := runManagementSystemctl(ctx, "stop"); err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				return fmt.Sprintf("停止服务失败：%v", err), nil
			}
			stoppedService = true
		}
	}

	resetErr := resetAdministratorPassword(terminal, path)
	if !stoppedService {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(resetErr, io.EOF) {
			return "", resetErr
		}
		if resetErr != nil {
			return resetErr.Error(), nil
		}
		return "管理员密码已重置。请启动服务后用新密码登录。", nil
	}

	// 独占文件锁已在 resetAdministratorPassword 返回时释放，此时可安全恢复服务运行。
	_, writeErr := fmt.Fprintln(terminal, "正在重新启动服务...")
	restartCtx := ctx
	var cancel context.CancelFunc
	if restartCtx.Err() != nil {
		restartCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
	}
	_, startErr := runManagementSystemctl(restartCtx, "start")

	if ctx.Err() != nil {
		statusLine := "服务已重新启动。"
		if startErr != nil {
			statusLine = fmt.Sprintf("重新启动服务失败：%v", startErr)
		}
		_, _ = fmt.Fprintln(terminal, statusLine)
		return "", ctx.Err()
	}
	if writeErr != nil {
		return "", writeErr
	}
	if errors.Is(resetErr, io.EOF) {
		statusLine := "已取消重置，服务已重新启动。"
		if startErr != nil {
			statusLine = fmt.Sprintf("已取消重置，但重新启动服务失败：%v", startErr)
		}
		if _, err := fmt.Fprintln(terminal, statusLine); err != nil {
			return "", err
		}
		return "", resetErr
	}
	if resetErr != nil {
		if startErr != nil {
			return fmt.Sprintf("%s\n重新启动服务失败：%v", resetErr.Error(), startErr), nil
		}
		return fmt.Sprintf("%s\n服务已重新启动。", resetErr.Error()), nil
	}
	if startErr != nil {
		return fmt.Sprintf("管理员密码已重置，但重新启动服务失败：%v", startErr), nil
	}
	return "管理员密码已重置，服务已重新启动。请使用新密码登录。", nil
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
