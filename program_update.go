package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (a *app) programUpdateRequestPath() string {
	return filepath.Join(filepath.Dir(a.settingsPath), "update.request")
}

func (a *app) programUpdateStatus() string {
	if a.updateStatusDir == "" {
		return "unavailable"
	}
	if _, err := os.Stat(filepath.Join(a.updateStatusDir, "ready")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "unavailable"
		}
		slog.Error("read program updater availability", "error", err)
		return "status-error"
	}
	if _, err := os.Lstat(a.programUpdateRequestPath()); err == nil {
		return "pending"
	} else if !errors.Is(err, os.ErrNotExist) {
		slog.Error("read program update request", "error", err)
		return "status-error"
	}
	data, err := os.ReadFile(filepath.Join(a.updateStatusDir, "result"))
	if errors.Is(err, os.ErrNotExist) {
		return "idle"
	}
	if err != nil {
		slog.Error("read program update result", "error", err)
		return "status-error"
	}
	status := strings.TrimSpace(string(data))
	switch status {
	case "current", "newer", "updated", "failed", "rolled-back", "rollback-failed":
		return status
	default:
		slog.Error("invalid program update result", "status", status)
		return "status-error"
	}
}

func (a *app) showProgramUpdate(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, a.programUpdateStatus())
}

func (a *app) requestProgramUpdate(w http.ResponseWriter, r *http.Request) {
	switch a.programUpdateStatus() {
	case "unavailable", "status-error", "rollback-failed":
		a.renderSettings(w, r, http.StatusConflict, adminView{ProgramUpdateError: "当前无法启动程序更新。"})
		return
	case "pending":
		http.Redirect(w, r, "/settings#program-update", http.StatusSeeOther)
		return
	}
	request, err := os.OpenFile(a.programUpdateRequestPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		err = request.Close()
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		slog.Error("queue program update", "error", err)
		a.renderSettings(w, r, http.StatusInternalServerError, adminView{ProgramUpdateError: "无法提交更新请求，请检查服务日志。"})
		return
	}
	http.Redirect(w, r, "/settings#program-update", http.StatusSeeOther)
}
